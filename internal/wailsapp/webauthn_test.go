package wailsapp

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
)

const (
	passkeyTestHost   = "macbook-pro-di-mehdi.tail1529d0.ts.net"
	passkeyTestOrigin = "https://" + passkeyTestHost
)

type softwareAuthenticator struct {
	rpID      string
	origin    string
	key       *ecdsa.PrivateKey
	credID    []byte
	signCount uint32
}

func newSoftwareAuthenticator(t *testing.T, rpID, origin string) *softwareAuthenticator {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	credID := make([]byte, 16)
	if _, err := rand.Read(credID); err != nil {
		t.Fatal(err)
	}
	return &softwareAuthenticator{rpID: rpID, origin: origin, key: key, credID: credID}
}

func b64urlBytes(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

func (a *softwareAuthenticator) registrationResponse(t *testing.T, challenge string) string {
	t.Helper()
	clientData, err := json.Marshal(map[string]any{
		"type":      "webauthn.create",
		"challenge": challenge,
		"origin":    a.origin,
		"crossOrigin": false,
	})
	if err != nil {
		t.Fatal(err)
	}
	rpHash := sha256.Sum256([]byte(a.rpID))
	authData := make([]byte, 0, 128)
	authData = append(authData, rpHash[:]...)
	authData = append(authData, 0x45) // user present | user verified | attested credential data
	authData = binary.BigEndian.AppendUint32(authData, a.signCount)
	authData = append(authData, make([]byte, 16)...) // AAGUID
	authData = binary.BigEndian.AppendUint16(authData, uint16(len(a.credID)))
	authData = append(authData, a.credID...)
	cose, err := cbor.Marshal(map[int]any{
		1:  2,
		3:  -7,
		-1: 1,
		-2: a.key.PublicKey.X.FillBytes(make([]byte, 32)),
		-3: a.key.PublicKey.Y.FillBytes(make([]byte, 32)),
	})
	if err != nil {
		t.Fatal(err)
	}
	authData = append(authData, cose...)
	attestation, err := cbor.Marshal(map[string]any{
		"fmt":      "none",
		"attStmt":  map[string]any{},
		"authData": authData,
	})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]any{
		"id":    b64urlBytes(a.credID),
		"rawId": b64urlBytes(a.credID),
		"type":  "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64urlBytes(clientData),
			"attestationObject": b64urlBytes(attestation),
			"transports":        []string{"internal"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(payload)
}

func (a *softwareAuthenticator) assertionResponse(t *testing.T, challenge string) string {
	t.Helper()
	clientData, err := json.Marshal(map[string]any{
		"type":      "webauthn.get",
		"challenge": challenge,
		"origin":    a.origin,
		"crossOrigin": false,
	})
	if err != nil {
		t.Fatal(err)
	}
	a.signCount++
	rpHash := sha256.Sum256([]byte(a.rpID))
	authData := make([]byte, 0, 64)
	authData = append(authData, rpHash[:]...)
	authData = append(authData, 0x05) // user present | user verified
	authData = binary.BigEndian.AppendUint32(authData, a.signCount)
	clientHash := sha256.Sum256(clientData)
	signed := make([]byte, 0, len(authData)+len(clientHash))
	signed = append(signed, authData...)
	signed = append(signed, clientHash[:]...)
	digest := sha256.Sum256(signed)
	signature, err := ecdsa.SignASN1(rand.Reader, a.key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]any{
		"id":    b64urlBytes(a.credID),
		"rawId": b64urlBytes(a.credID),
		"type":  "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64urlBytes(clientData),
			"authenticatorData": b64urlBytes(authData),
			"signature":         b64urlBytes(signature),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(payload)
}

func passkeyCall(t *testing.T, handler http.Handler, method, target, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	req.Header.Set("X-Forwarded-Host", passkeyTestHost)
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("Content-Type", "application/json")
	req.UserAgent()
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

type passkeyCeremonyResponse struct {
	Ceremony string `json:"ceremony"`
	PublicKey struct {
		Challenge       string `json:"challenge"`
		RP              struct {
			ID string `json:"id"`
		} `json:"rp"`
		User struct {
			ID string `json:"id"`
		} `json:"user"`
		AllowCredentials []struct {
			ID string `json:"id"`
		} `json:"allowCredentials"`
	} `json:"publicKey"`
}

func newPasskeyTestWeb(t *testing.T) (*mobileWeb, *Service, string, http.Handler) {
	t.Helper()
	service, _, key, _ := setupMobileWebTest(t)
	assets, err := fs.Sub(webuiAssets, "webui")
	if err != nil {
		t.Fatal(err)
	}
	web := &mobileWeb{
		service:  service,
		key:      key,
		assets:   assets,
		passkeys: newPasskeyAuth(),
	}
	return web, service, key, withMobileWebSecurity(web)
}

func decodeCeremony(t *testing.T, rec *httptest.ResponseRecorder) passkeyCeremonyResponse {
	t.Helper()
	var out passkeyCeremonyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode ceremony: %v body=%s", err, rec.Body.String())
	}
	if out.Ceremony == "" || out.PublicKey.Challenge == "" {
		t.Fatalf("incomplete ceremony: %s", rec.Body.String())
	}
	return out
}

func TestPasskeyRPFromRequest(t *testing.T) {
	cases := []struct {
		name       string
		host       string
		forwardedHost string
		forwardedProto string
		wantRPID   string
		wantOrigin string
		wantErr    bool
	}{
		{name: "funnel host forwarded", host: "127.0.0.1:4318", forwardedHost: passkeyTestHost, forwardedProto: "https", wantRPID: passkeyTestHost, wantOrigin: passkeyTestOrigin},
		{name: "host header only", host: passkeyTestHost, wantRPID: passkeyTestHost, wantOrigin: passkeyTestOrigin},
		{name: "localhost with port", host: "localhost:4318", wantRPID: "localhost", wantOrigin: "http://localhost:4318"},
		{name: "loopback ip rejected", host: "127.0.0.1:4318", wantErr: true},
		{name: "ipv6 loopback rejected", host: "[::1]:4318", wantErr: true},
		{name: "invalid host rejected", host: "bad host!", wantErr: true},
		{name: "https default port stripped", host: "example.com:443", wantRPID: "example.com", wantOrigin: "https://example.com"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			req.Host = tc.host
			if tc.forwardedHost != "" {
				req.Header.Set("X-Forwarded-Host", tc.forwardedHost)
			}
			if tc.forwardedProto != "" {
				req.Header.Set("X-Forwarded-Proto", tc.forwardedProto)
			}
			rpID, origin, err := passkeyRP(req)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("passkeyRP(%q) = %q %q, want error", tc.host, rpID, origin)
				}
				return
			}
			if err != nil {
				t.Fatalf("passkeyRP(%q): %v", tc.host, err)
			}
			if rpID != tc.wantRPID || origin != tc.wantOrigin {
				t.Fatalf("passkeyRP(%q) = %q %q, want %q %q", tc.host, rpID, origin, tc.wantRPID, tc.wantOrigin)
			}
		})
	}
}

func TestMobileWebPasskeyRegisterAndLogin(t *testing.T) {
	web, _, key, handler := newPasskeyTestWeb(t)
	cookie := &http.Cookie{Name: webKeyCookieName, Value: key}

	// Status before any passkey.
	rec := passkeyCall(t, handler, http.MethodGet, "/api/auth/status", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("auth status = %d", rec.Code)
	}
	var status map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status["authenticated"] != false || status["passkeys"] != float64(0) || status["supported"] != true {
		t.Fatalf("initial auth status = %v", status)
	}

	// Registration begins only with a valid session.
	rec = passkeyCall(t, handler, http.MethodPost, "/api/webauthn/register/begin", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("register begin without session = %d, want 401", rec.Code)
	}
	rec = passkeyCall(t, handler, http.MethodPost, "/api/webauthn/login/begin", "{}")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("login begin without passkey = %d, want 404", rec.Code)
	}

	rec = passkeyCall(t, handler, http.MethodPost, "/api/webauthn/register/begin", "", cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("register begin = %d body=%s", rec.Code, rec.Body.String())
	}
	begin := decodeCeremony(t, rec)
	if begin.PublicKey.RP.ID != passkeyTestHost {
		t.Fatalf("rp.id = %q, want %q", begin.PublicKey.RP.ID, passkeyTestHost)
	}
	if begin.PublicKey.User.ID == "" {
		t.Fatal("user.id missing from registration options")
	}

	auth := newSoftwareAuthenticator(t, passkeyTestHost, passkeyTestOrigin)
	finishBody := auth.registrationResponse(t, begin.PublicKey.Challenge)
	rec = passkeyCall(t, handler, http.MethodPost, "/api/webauthn/register/finish?ceremony="+begin.Ceremony, finishBody, cookie)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"passkeys":1`) {
		t.Fatalf("register finish = %d body=%s", rec.Code, rec.Body.String())
	}
	// A ceremony id is single use.
	rec = passkeyCall(t, handler, http.MethodPost, "/api/webauthn/register/finish?ceremony="+begin.Ceremony, finishBody, cookie)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("replayed register finish = %d, want 400", rec.Code)
	}

	// The credential file is private and survives a fresh handler.
	path, err := passkeyStorePath()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("passkey store missing: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("passkey store perm = %o, want 600", perm)
	}

	reloaded := &mobileWeb{service: web.service, key: key, assets: web.assets, passkeys: newPasskeyAuth()}
	reloadedHandler := withMobileWebSecurity(reloaded)
	rec = passkeyCall(t, reloadedHandler, http.MethodGet, "/api/auth/status", "", cookie)
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status["passkeys"] != float64(1) {
		t.Fatalf("passkeys after reload = %v", status["passkeys"])
	}

	// Login begin lists the registered credential.
	rec = passkeyCall(t, reloadedHandler, http.MethodPost, "/api/webauthn/login/begin", "{}")
	if rec.Code != http.StatusOK {
		t.Fatalf("login begin = %d body=%s", rec.Code, rec.Body.String())
	}
	loginBegin := decodeCeremony(t, rec)
	if len(loginBegin.PublicKey.AllowCredentials) != 1 || loginBegin.PublicKey.AllowCredentials[0].ID != b64urlBytes(auth.credID) {
		t.Fatalf("allowCredentials = %+v", loginBegin.PublicKey.AllowCredentials)
	}

	// An assertion from another origin is refused.
	evil := &softwareAuthenticator{rpID: auth.rpID, origin: "https://evil.example", key: auth.key, credID: auth.credID, signCount: auth.signCount}
	rec = passkeyCall(t, reloadedHandler, http.MethodPost, "/api/webauthn/login/finish?ceremony="+loginBegin.Ceremony, evil.assertionResponse(t, loginBegin.PublicKey.Challenge))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong-origin login finish = %d, want 401", rec.Code)
	}

	// The right assertion yields a session token.
	rec = passkeyCall(t, reloadedHandler, http.MethodPost, "/api/webauthn/login/begin", "{}")
	loginBegin = decodeCeremony(t, rec)
	rec = passkeyCall(t, reloadedHandler, http.MethodPost, "/api/webauthn/login/finish?ceremony="+loginBegin.Ceremony, auth.assertionResponse(t, loginBegin.PublicKey.Challenge))
	if rec.Code != http.StatusOK {
		t.Fatalf("login finish = %d body=%s", rec.Code, rec.Body.String())
	}
	var login struct {
		Token     string `json:"token"`
		ExpiresAt string `json:"expiresAt"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &login); err != nil {
		t.Fatal(err)
	}
	if login.Token == "" || login.Token == key || login.ExpiresAt == "" {
		t.Fatalf("login response = %+v", login)
	}
	// Replaying the finished ceremony is refused.
	rec = passkeyCall(t, reloadedHandler, http.MethodPost, "/api/webauthn/login/finish?ceremony="+loginBegin.Ceremony, auth.assertionResponse(t, loginBegin.PublicKey.Challenge))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("replayed login finish = %d, want 401", rec.Code)
	}

	// The session token authorizes the API.
	req := httptest.NewRequest(http.MethodGet, "/api/snapshot", nil)
	req.Header.Set("Authorization", "Bearer "+login.Token)
	snap := httptest.NewRecorder()
	reloadedHandler.ServeHTTP(snap, req)
	if snap.Code != http.StatusOK {
		t.Fatalf("snapshot with passkey session = %d", snap.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/snapshot", nil)
	req.Header.Set("Authorization", "Bearer not-a-session-token")
	snap = httptest.NewRecorder()
	reloadedHandler.ServeHTTP(snap, req)
	if snap.Code != http.StatusUnauthorized {
		t.Fatalf("snapshot with bogus session = %d, want 401", snap.Code)
	}

	// The updated sign counter is persisted.
	storedData, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stored passkeyFile
	if err := json.Unmarshal(storedData, &stored); err != nil {
		t.Fatal(err)
	}
	if len(stored.Credentials) != 1 || stored.Credentials[0].Credential.Authenticator.SignCount != 1 {
		t.Fatalf("stored credentials = %+v", stored.Credentials)
	}
	if stored.Credentials[0].Name == "" {
		t.Fatal("stored passkey has no device name")
	}
	// The session expires with the clock.
	reloaded.passkeys.now = func() time.Time { return time.Now().Add(passkeySessionTTL + time.Minute) }
	req = httptest.NewRequest(http.MethodGet, "/api/snapshot", nil)
	req.Header.Set("Authorization", "Bearer "+login.Token)
	snap = httptest.NewRecorder()
	reloadedHandler.ServeHTTP(snap, req)
	if snap.Code != http.StatusUnauthorized {
		t.Fatalf("expired session = %d, want 401", snap.Code)
	}
}

func TestMobileWebPasskeyCeremonyExpiryAndHostIsolation(t *testing.T) {
	web, _, key, handler := newPasskeyTestWeb(t)
	cookie := &http.Cookie{Name: webKeyCookieName, Value: key}

	rec := passkeyCall(t, handler, http.MethodPost, "/api/webauthn/register/begin", "", cookie)
	begin := decodeCeremony(t, rec)
	auth := newSoftwareAuthenticator(t, passkeyTestHost, passkeyTestOrigin)

	web.passkeys.now = func() time.Time { return time.Now().Add(passkeyCeremonyTTL + time.Minute) }
	rec = passkeyCall(t, handler, http.MethodPost, "/api/webauthn/register/finish?ceremony="+begin.Ceremony, auth.registrationResponse(t, begin.PublicKey.Challenge), cookie)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expired register ceremony = %d, want 400", rec.Code)
	}
	web.passkeys.now = time.Now

	// Register on the funnel host.
	rec = passkeyCall(t, handler, http.MethodPost, "/api/webauthn/register/begin", "", cookie)
	begin = decodeCeremony(t, rec)
	rec = passkeyCall(t, handler, http.MethodPost, "/api/webauthn/register/finish?ceremony="+begin.Ceremony, auth.registrationResponse(t, begin.PublicKey.Challenge), cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("register finish = %d body=%s", rec.Code, rec.Body.String())
	}

	// Another host cannot see or use those credentials.
	req := httptest.NewRequest(http.MethodGet, "/api/auth/status", nil)
	req.Host = "other.tailnet.ts.net"
	otherRec := httptest.NewRecorder()
	handler.ServeHTTP(otherRec, req)
	var status map[string]any
	if err := json.Unmarshal(otherRec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status["passkeys"] != float64(0) || status["supported"] != true {
		t.Fatalf("other host status = %v", status)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/webauthn/login/begin", strings.NewReader("{}"))
	req.Host = "other.tailnet.ts.net"
	otherRec = httptest.NewRecorder()
	handler.ServeHTTP(otherRec, req)
	if otherRec.Code != http.StatusNotFound {
		t.Fatalf("login begin on other host = %d, want 404", otherRec.Code)
	}
}
