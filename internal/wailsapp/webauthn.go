package wailsapp

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

const (
	// passkeyFileName holds the registered WebAuthn credentials next to the
	// web key. It never leaves the machine and is mode 0600.
	passkeyFileName = "web-passkeys.json"

	passkeyCeremonyTTL   = 5 * time.Minute
	passkeySessionTTL    = 12 * time.Hour
	passkeyMaxCeremonies = 16
	passkeyMaxSessions   = 32
	passkeyRequestBytes  = 64 << 10

	passkeyCeremonyRegister = "register"
	passkeyCeremonyLogin    = "login"
)

var errPasskeyHostUnsupported = errors.New("passkey: host cannot be a relying party")

type storedPasskey struct {
	RPID       string              `json:"rpId"`
	Name       string              `json:"name,omitempty"`
	CreatedAt  time.Time           `json:"createdAt"`
	LastUsedAt time.Time           `json:"lastUsedAt,omitempty"`
	Credential webauthn.Credential `json:"credential"`
}

type passkeyFile struct {
	UserID      []byte          `json:"userId"`
	Credentials []storedPasskey `json:"credentials"`
}

type pendingCeremony struct {
	kind    string
	rpID    string
	session webauthn.SessionData
	expires time.Time
}

// passkeyAuth owns the WebAuthn credential store, the pending ceremonies and
// the in-memory session tokens issued after a passkey login. Sessions live
// only in memory on purpose: restarting the app (or reloading the page, since
// the client keeps its token in memory) asks for the biometric again.
type passkeyAuth struct {
	mu         sync.Mutex
	now        func() time.Time
	loaded     bool
	userID     []byte
	passkeys   []storedPasskey
	ceremonies map[string]pendingCeremony
	sessions   map[string]time.Time
}

func newPasskeyAuth() *passkeyAuth {
	return &passkeyAuth{
		now:        time.Now,
		ceremonies: make(map[string]pendingCeremony),
		sessions:   make(map[string]time.Time),
	}
}

func passkeyStorePath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate user config: %w", err)
	}
	return filepath.Join(dir, "QuotaVault", passkeyFileName), nil
}

// ---------------------------------------------------------------------------
// Store

func (p *passkeyAuth) ensureLoadedLocked() {
	if p.loaded {
		return
	}
	p.loaded = true
	path, err := passkeyStorePath()
	if err != nil {
		slog.Warn("passkey store unavailable", "error", err)
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			slog.Warn("read passkey store failed", "error", err)
		}
		return
	}
	var file passkeyFile
	if err := json.Unmarshal(data, &file); err != nil {
		slog.Warn("passkey store is corrupt", "error", err)
		return
	}
	if len(file.UserID) > 0 {
		p.userID = file.UserID
	}
	p.passkeys = file.Credentials
}

func (p *passkeyAuth) saveLocked() error {
	if len(p.userID) == 0 {
		return errors.New("passkey: missing user id")
	}
	path, err := passkeyStorePath()
	if err != nil {
		return err
	}
	payload, err := json.MarshalIndent(passkeyFile{UserID: p.userID, Credentials: p.passkeys}, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, passkeyFileName+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func (p *passkeyAuth) credentialsForRPLocked(rpID string) []webauthn.Credential {
	list := make([]webauthn.Credential, 0, len(p.passkeys))
	for _, stored := range p.passkeys {
		if strings.EqualFold(stored.RPID, rpID) {
			list = append(list, stored.Credential)
		}
	}
	return list
}

func (p *passkeyAuth) countForRP(rpID string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLoadedLocked()
	count := 0
	for _, stored := range p.passkeys {
		if strings.EqualFold(stored.RPID, rpID) {
			count++
		}
	}
	return count
}

func (p *passkeyAuth) userForRP(rpID string, createID bool) (*webAuthnUser, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLoadedLocked()
	id := p.userID
	if len(id) == 0 {
		if !createID {
			return nil, errors.New("passkey: no user registered")
		}
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return nil, fmt.Errorf("create passkey user id: %w", err)
		}
		id = raw
		p.userID = raw
	}
	return &webAuthnUser{
		id:          id,
		name:        "quotavault",
		displayName: "QuotaVault",
		credentials: p.credentialsForRPLocked(rpID),
	}, nil
}

func (p *passkeyAuth) addPasskey(rpID, name string, credential *webauthn.Credential) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLoadedLocked()
	if len(p.userID) == 0 {
		return 0, errors.New("passkey: missing user id")
	}
	p.passkeys = append(p.passkeys, storedPasskey{
		RPID:       rpID,
		Name:       name,
		CreatedAt:  p.now(),
		Credential: *credential,
	})
	if err := p.saveLocked(); err != nil {
		p.passkeys = p.passkeys[:len(p.passkeys)-1]
		return 0, err
	}
	count := 0
	for _, stored := range p.passkeys {
		if strings.EqualFold(stored.RPID, rpID) {
			count++
		}
	}
	return count, nil
}

func (p *passkeyAuth) recordPasskeyUse(rpID string, credential *webauthn.Credential) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.passkeys {
		stored := &p.passkeys[i]
		if strings.EqualFold(stored.RPID, rpID) && bytes.Equal(stored.Credential.ID, credential.ID) {
			stored.Credential = *credential
			stored.LastUsedAt = p.now()
			if err := p.saveLocked(); err != nil {
				slog.Warn("update passkey store failed", "error", err)
			}
			return
		}
	}
}

func (p *passkeyAuth) putCeremonyLocked(ceremony pendingCeremony) (string, error) {
	now := p.now()
	for id, pending := range p.ceremonies {
		if now.After(pending.expires) {
			delete(p.ceremonies, id)
		}
	}
	if len(p.ceremonies) >= passkeyMaxCeremonies {
		return "", errors.New("passkey: too many pending ceremonies")
	}
	id, err := randomPasskeyToken(16)
	if err != nil {
		return "", err
	}
	p.ceremonies[id] = ceremony
	return id, nil
}

func (p *passkeyAuth) takeCeremony(id, kind, rpID string) (pendingCeremony, bool) {
	if id == "" {
		return pendingCeremony{}, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	ceremony, ok := p.ceremonies[id]
	if !ok {
		return pendingCeremony{}, false
	}
	delete(p.ceremonies, id)
	if ceremony.kind != kind || !strings.EqualFold(ceremony.rpID, rpID) || p.now().After(ceremony.expires) {
		return pendingCeremony{}, false
	}
	return ceremony, true
}

func (p *passkeyAuth) issueSession() (string, time.Time, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	for token, expires := range p.sessions {
		if now.After(expires) {
			delete(p.sessions, token)
		}
	}
	if len(p.sessions) >= passkeyMaxSessions {
		var oldest string
		var oldestExpiry time.Time
		for token, expires := range p.sessions {
			if oldest == "" || expires.Before(oldestExpiry) {
				oldest, oldestExpiry = token, expires
			}
		}
		delete(p.sessions, oldest)
	}
	token, err := randomPasskeyToken(32)
	if err != nil {
		return "", time.Time{}, err
	}
	expires := now.Add(passkeySessionTTL)
	p.sessions[token] = expires
	return token, expires, nil
}

func (p *passkeyAuth) sessionValid(token string) bool {
	if token == "" {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	expires, ok := p.sessions[token]
	if !ok {
		return false
	}
	if p.now().After(expires) {
		delete(p.sessions, token)
		return false
	}
	return true
}

func randomPasskeyToken(size int) (string, error) {
	raw := make([]byte, size)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate passkey token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// ---------------------------------------------------------------------------
// WebAuthn user

type webAuthnUser struct {
	id          []byte
	name        string
	displayName string
	credentials []webauthn.Credential
}

func (u *webAuthnUser) WebAuthnID() []byte                         { return u.id }
func (u *webAuthnUser) WebAuthnName() string                       { return u.name }
func (u *webAuthnUser) WebAuthnDisplayName() string                { return u.displayName }
func (u *webAuthnUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

// ---------------------------------------------------------------------------
// Relying party derived from the request

func firstHeaderValue(raw string) string {
	if idx := strings.Index(raw, ","); idx >= 0 {
		raw = raw[:idx]
	}
	return strings.TrimSpace(raw)
}

// passkeyRP derives the WebAuthn relying-party id and origin from the request.
// Tailscale Funnel forwards the public host and proto in X-Forwarded-* headers;
// without them the Host header is used. Loopback localhost works for local
// browser testing; bare IPs are rejected because WebAuthn cannot bind to them.
func passkeyRP(r *http.Request) (rpID, origin string, err error) {
	host := firstHeaderValue(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = strings.TrimSpace(r.Host)
	}
	if host == "" {
		return "", "", errPasskeyHostUnsupported
	}
	hostOnly := host
	port := ""
	if h, p, splitErr := net.SplitHostPort(host); splitErr == nil {
		hostOnly, port = h, p
	}
	hostOnly = strings.ToLower(strings.TrimSuffix(strings.Trim(hostOnly, "[]"), "."))
	if hostOnly == "" {
		return "", "", errPasskeyHostUnsupported
	}
	if hostOnly == "localhost" {
		origin = "http://localhost"
		if port != "" {
			origin += ":" + port
		}
		return "localhost", origin, nil
	}
	if net.ParseIP(hostOnly) != nil || !validPasskeyHostname(hostOnly) {
		return "", "", errPasskeyHostUnsupported
	}
	scheme := "https"
	if proto := strings.ToLower(firstHeaderValue(r.Header.Get("X-Forwarded-Proto"))); proto == "http" || proto == "https" {
		scheme = proto
	}
	origin = scheme + "://" + hostOnly
	if port != "" && !(scheme == "https" && port == "443") && !(scheme == "http" && port == "80") {
		origin += ":" + port
	}
	return hostOnly, origin, nil
}

func validPasskeyHostname(host string) bool {
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '-' {
				return false
			}
		}
	}
	return true
}

func newPasskeyWebAuthn(rpID, origin string) (*webauthn.WebAuthn, error) {
	return webauthn.New(&webauthn.Config{
		RPDisplayName: "QuotaVault",
		RPID:          rpID,
		RPOrigins:     []string{origin},
	})
}

func passkeyDeviceName(r *http.Request) string {
	ua := strings.ToLower(r.UserAgent())
	switch {
	case strings.Contains(ua, "iphone"):
		return "iPhone"
	case strings.Contains(ua, "ipad"):
		return "iPad"
	case strings.Contains(ua, "android"):
		return "Android"
	case strings.Contains(ua, "macintosh"), strings.Contains(ua, "mac os"):
		return "Mac"
	case strings.Contains(ua, "windows"):
		return "Windows"
	case strings.Contains(ua, "linux"):
		return "Linux"
	default:
		return "Device"
	}
}

// ---------------------------------------------------------------------------
// HTTP handlers

func mobileMethodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeMobileJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
}

// serveAuthStatus tells the login screen whether a passkey is registered for
// this host and whether the host can host one at all.
func (m *mobileWeb) serveAuthStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		mobileMethodNotAllowed(w, "GET, HEAD")
		return
	}
	payload := map[string]any{
		"authenticated": m.authorized(r),
		"passkeys":      0,
		"supported":     false,
	}
	if rpID, _, err := passkeyRP(r); err == nil {
		payload["supported"] = true
		payload["passkeys"] = m.passkeys.countForRP(rpID)
	}
	writeMobileJSON(w, http.StatusOK, payload)
}

// servePasskeyRegisterBegin starts adding a passkey (Face ID / Touch ID) to an
// already authenticated session. The key or an existing session authorizes it.
func (m *mobileWeb) servePasskeyRegisterBegin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		mobileMethodNotAllowed(w, "POST")
		return
	}
	if !m.authorized(r) {
		writeMobileJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		return
	}
	rpID, origin, err := passkeyRP(r)
	if err != nil {
		writeMobileJSON(w, http.StatusBadRequest, map[string]any{"error": "passkey_unsupported"})
		return
	}
	wan, err := newPasskeyWebAuthn(rpID, origin)
	if err != nil {
		slog.Warn("passkey configuration failed", "error", err)
		writeMobileJSON(w, http.StatusInternalServerError, map[string]any{"error": "unavailable"})
		return
	}
	user, err := m.passkeys.userForRP(rpID, true)
	if err != nil {
		slog.Warn("passkey user unavailable", "error", err)
		writeMobileJSON(w, http.StatusInternalServerError, map[string]any{"error": "unavailable"})
		return
	}
	creation, session, err := wan.BeginRegistration(user,
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			AuthenticatorAttachment: protocol.Platform,
			ResidentKey:             protocol.ResidentKeyRequirementPreferred,
			UserVerification:        protocol.VerificationRequired,
		}),
		webauthn.WithExclusions(webauthn.Credentials(user.WebAuthnCredentials()).CredentialDescriptors()),
		webauthn.WithConveyancePreference(protocol.PreferNoAttestation),
	)
	if err != nil {
		slog.Warn("passkey registration begin failed", "error", err)
		writeMobileJSON(w, http.StatusInternalServerError, map[string]any{"error": "unavailable"})
		return
	}
	m.passkeys.mu.Lock()
	ceremonyID, err := m.passkeys.putCeremonyLocked(pendingCeremony{
		kind:    passkeyCeremonyRegister,
		rpID:    rpID,
		session: *session,
		expires: m.passkeys.now().Add(passkeyCeremonyTTL),
	})
	m.passkeys.mu.Unlock()
	if err != nil {
		writeMobileJSON(w, http.StatusTooManyRequests, map[string]any{"error": "busy"})
		return
	}
	writeMobileJSON(w, http.StatusOK, map[string]any{
		"ceremony":  ceremonyID,
		"publicKey": creation.Response,
	})
}

func (m *mobileWeb) servePasskeyRegisterFinish(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		mobileMethodNotAllowed(w, "POST")
		return
	}
	if !m.authorized(r) {
		writeMobileJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		return
	}
	rpID, origin, err := passkeyRP(r)
	if err != nil {
		writeMobileJSON(w, http.StatusBadRequest, map[string]any{"error": "passkey_unsupported"})
		return
	}
	ceremony, ok := m.passkeys.takeCeremony(r.URL.Query().Get("ceremony"), passkeyCeremonyRegister, rpID)
	if !ok {
		writeMobileJSON(w, http.StatusBadRequest, map[string]any{"error": "passkey_expired"})
		return
	}
	wan, err := newPasskeyWebAuthn(rpID, origin)
	if err != nil {
		slog.Warn("passkey configuration failed", "error", err)
		writeMobileJSON(w, http.StatusInternalServerError, map[string]any{"error": "unavailable"})
		return
	}
	user, err := m.passkeys.userForRP(rpID, true)
	if err != nil {
		writeMobileJSON(w, http.StatusInternalServerError, map[string]any{"error": "unavailable"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, passkeyRequestBytes)
	credential, err := wan.FinishRegistration(user, ceremony.session, r)
	if err != nil {
		slog.Warn("passkey registration failed", "error", err)
		writeMobileJSON(w, http.StatusBadRequest, map[string]any{"error": "passkey_failed"})
		return
	}
	count, err := m.passkeys.addPasskey(rpID, passkeyDeviceName(r), credential)
	if err != nil {
		slog.Warn("save passkey failed", "error", err)
		writeMobileJSON(w, http.StatusInternalServerError, map[string]any{"error": "unavailable"})
		return
	}
	writeMobileJSON(w, http.StatusOK, map[string]any{"ok": true, "passkeys": count})
}

func (m *mobileWeb) servePasskeyLoginBegin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		mobileMethodNotAllowed(w, "POST")
		return
	}
	rpID, origin, err := passkeyRP(r)
	if err != nil {
		writeMobileJSON(w, http.StatusBadRequest, map[string]any{"error": "passkey_unsupported"})
		return
	}
	if m.passkeys.countForRP(rpID) == 0 {
		writeMobileJSON(w, http.StatusNotFound, map[string]any{"error": "no_passkey"})
		return
	}
	wan, err := newPasskeyWebAuthn(rpID, origin)
	if err != nil {
		slog.Warn("passkey configuration failed", "error", err)
		writeMobileJSON(w, http.StatusInternalServerError, map[string]any{"error": "unavailable"})
		return
	}
	user, err := m.passkeys.userForRP(rpID, false)
	if err != nil {
		writeMobileJSON(w, http.StatusNotFound, map[string]any{"error": "no_passkey"})
		return
	}
	assertion, session, err := wan.BeginLogin(user, webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		slog.Warn("passkey login begin failed", "error", err)
		writeMobileJSON(w, http.StatusInternalServerError, map[string]any{"error": "unavailable"})
		return
	}
	m.passkeys.mu.Lock()
	ceremonyID, err := m.passkeys.putCeremonyLocked(pendingCeremony{
		kind:    passkeyCeremonyLogin,
		rpID:    rpID,
		session: *session,
		expires: m.passkeys.now().Add(passkeyCeremonyTTL),
	})
	m.passkeys.mu.Unlock()
	if err != nil {
		writeMobileJSON(w, http.StatusTooManyRequests, map[string]any{"error": "busy"})
		return
	}
	writeMobileJSON(w, http.StatusOK, map[string]any{
		"ceremony":  ceremonyID,
		"publicKey": assertion.Response,
	})
}

func (m *mobileWeb) servePasskeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		mobileMethodNotAllowed(w, "POST")
		return
	}
	rpID, origin, err := passkeyRP(r)
	if err != nil {
		m.rejectLogin(w)
		return
	}
	ceremony, ok := m.passkeys.takeCeremony(r.URL.Query().Get("ceremony"), passkeyCeremonyLogin, rpID)
	if !ok {
		m.rejectLogin(w)
		return
	}
	wan, err := newPasskeyWebAuthn(rpID, origin)
	if err != nil {
		slog.Warn("passkey configuration failed", "error", err)
		writeMobileJSON(w, http.StatusInternalServerError, map[string]any{"error": "unavailable"})
		return
	}
	user, err := m.passkeys.userForRP(rpID, false)
	if err != nil {
		m.rejectLogin(w)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, passkeyRequestBytes)
	credential, err := wan.FinishLogin(user, ceremony.session, r)
	if err != nil {
		slog.Warn("passkey login failed", "error", err)
		m.rejectLogin(w)
		return
	}
	m.passkeys.recordPasskeyUse(rpID, credential)
	token, expires, err := m.passkeys.issueSession()
	if err != nil {
		writeMobileJSON(w, http.StatusInternalServerError, map[string]any{"error": "unavailable"})
		return
	}
	writeMobileJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"token":     token,
		"expiresAt": expires.UTC().Format(time.RFC3339),
	})
}
