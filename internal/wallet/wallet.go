// Package wallet keeps the API keys the user saved for external AI services.
// The secret half lives in the operating system keychain; the settings file
// only ever sees a label, an endpoint and a masked preview.
package wallet

import (
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/zalando/go-keyring"
)

const (
	// MaxEntries bounds the wallet so the settings file and the widget stay small.
	MaxEntries = 12
	// MaxLabelRunes keeps the identifier readable in the settings list.
	MaxLabelRunes = 24
	// MaxEndpointRunes keeps an absurd paste out of the settings file.
	MaxEndpointRunes = 200
	// MaxSecretRunes is generous for a long JWT but still bounded.
	MaxSecretRunes = 512
)

var (
	ErrLabelRequired   = errors.New("wallet: a label is required")
	ErrEndpointInvalid = errors.New("wallet: the endpoint must be an http(s) URL")
	ErrSecretRequired  = errors.New("wallet: an API key is required")
	ErrSecretTooLong   = errors.New("wallet: the API key is too long")
	ErrDuplicate       = errors.New("wallet: an entry with this identifier already exists")
	ErrTooMany         = errors.New("wallet: too many entries")
	ErrNotFound        = errors.New("wallet: no entry with this identifier")
)

// Entry is the non-secret half of one saved key: what the settings file and
// the widget are allowed to see.
type Entry struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Endpoint string `json:"endpoint"`
	Preview  string `json:"preview,omitempty"`
}

// Store keeps the secret half of the entries. The keychain implementation is
// the production one; tests use MemoryStore.
type Store interface {
	Save(id, secret string) error
	Load(id string) (string, error)
	Delete(id string) error
}

// KeyringStore stores secrets in the operating system keychain (macOS
// Keychain, Windows Credential Manager, Secret Service on Linux).
type KeyringStore struct {
	Service string
}

// NewKeyringStore returns a keychain-backed Store under one service name.
func NewKeyringStore(service string) KeyringStore { return KeyringStore{Service: service} }

func (k KeyringStore) Save(id, secret string) error { return keyring.Set(k.Service, id, secret) }

func (k KeyringStore) Load(id string) (string, error) {
	secret, err := keyring.Get(k.Service, id)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNotFound
	}
	return secret, err
}

func (k KeyringStore) Delete(id string) error {
	err := keyring.Delete(k.Service, id)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

// MemoryStore is the in-memory Store used by tests.
type MemoryStore struct {
	mu     sync.Mutex
	values map[string]string
}

func NewMemoryStore() *MemoryStore { return &MemoryStore{values: map[string]string{}} }

func (m *MemoryStore) Save(id, secret string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.values[id] = secret
	return nil
}

func (m *MemoryStore) Load(id string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	secret, ok := m.values[id]
	if !ok {
		return "", ErrNotFound
	}
	return secret, nil
}

func (m *MemoryStore) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.values, id)
	return nil
}

// ManualBalance stores a user-verified (e.g. AI-extracted and confirmed)
// balance for a provider that does not expose a standard billing API.
type ManualBalance struct {
	Amount    float64 `json:"amount"`
	Currency  string  `json:"currency"`
	Source    string  `json:"source,omitempty"`
	UpdatedAt string  `json:"updatedAt,omitempty"`
}

// BalanceState is the last known reading for one saved key, kept in memory so
// Settings and the widget can show it without probing again.
type BalanceState struct {
	Amount    float64
	Currency  string
	Text      string
	Source    string
	CheckedAt time.Time
	// Error is the short reason the last reading failed, empty on success.
	Error string
	// SignIn marks a service the user has to sign in to before it can be read.
	SignIn bool
	// Proposal holds a pending AI-extracted balance proposed when a provider's
	// deterministic parser broke. Never applied silently without confirmation.
	Proposal *BalanceProposal
}

// Source is the live view of the saved entries shared by the settings service
// and the wallet lane: the service writes it whenever the configuration
// changes, the lane reads it on every refresh.
type Source struct {
	mu       sync.RWMutex
	entries  []Entry
	balances map[string]BalanceState
	manual   map[string]ManualBalance
	store    Store
}

func NewSource(store Store) *Source {
	return &Source{
		store:    store,
		balances: map[string]BalanceState{},
		manual:   map[string]ManualBalance{},
	}
}

func (s *Source) Set(entries []Entry) {
	s.mu.Lock()
	s.entries = append([]Entry(nil), entries...)
	kept := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		kept[entry.ID] = struct{}{}
	}
	for id := range s.balances {
		if _, ok := kept[id]; !ok {
			delete(s.balances, id)
		}
	}
	s.mu.Unlock()
}

func (s *Source) Entries() []Entry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]Entry(nil), s.entries...)
}

// RecordBalance stores the latest reading (or failure reason) for one entry.
func (s *Source) RecordBalance(id string, state BalanceState) {
	if id == "" {
		return
	}
	if state.CheckedAt.IsZero() {
		state.CheckedAt = time.Now().UTC()
	}
	s.mu.Lock()
	if s.balances == nil {
		s.balances = map[string]BalanceState{}
	}
	s.balances[id] = state
	s.mu.Unlock()
}

// Balances returns a copy of every last known balance by entry id.
func (s *Source) Balances() map[string]BalanceState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	output := make(map[string]BalanceState, len(s.balances))
	for id, state := range s.balances {
		if state.Proposal != nil {
			copyProposal := *state.Proposal
			state.Proposal = &copyProposal
		}
		output[id] = state
	}
	return output
}

// ClearProposal removes any pending AI repair proposal for one entry.
func (s *Source) ClearProposal(id string) {
	if id == "" {
		return
	}
	s.mu.Lock()
	if state, ok := s.balances[id]; ok && state.Proposal != nil {
		state.Proposal = nil
		s.balances[id] = state
	}
	s.mu.Unlock()
}

// SetManualBalances replaces the user-confirmed fallback balances map and
// seeds missing in-memory readings so they appear before the next probe.
func (s *Source) SetManualBalances(items map[string]ManualBalance) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.manual == nil {
		s.manual = map[string]ManualBalance{}
	}
	clear(s.manual)
	for id, item := range items {
		currency := strings.ToUpper(strings.TrimSpace(item.Currency))
		if currency == "" {
			currency = "USD"
		}
		item.Currency = currency
		if item.Source == "" {
			item.Source = "ai-verified"
		}
		s.manual[id] = item
	}
}

// ManualBalance returns the stored user-confirmed balance for id, if any.
func (s *Source) ManualBalance(id string) (ManualBalance, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.manual[id]
	return item, ok
}

func (s *Source) Store() Store {
	if s == nil {
		return nil
	}
	return s.store
}

// NormalizeLabel keeps the identifier short and single-line.
func NormalizeLabel(value string) string {
	var output strings.Builder
	spacePending := false
	count := 0
	for _, r := range strings.TrimSpace(value) {
		if unicode.IsControl(r) {
			continue
		}
		if unicode.IsSpace(r) {
			spacePending = output.Len() > 0
			continue
		}
		if count >= MaxLabelRunes {
			break
		}
		if spacePending {
			output.WriteByte(' ')
			count++
			spacePending = false
		}
		output.WriteRune(r)
		count++
	}
	return output.String()
}

// NormalizeEndpoint accepts a bare host by assuming https, and rejects
// anything that is not an http(s) URL with a host. The result has no trailing
// slash so two spellings of the same base URL are one entry.
func NormalizeEndpoint(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + trimmed
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	parsed.Host = strings.ToLower(parsed.Host)
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	normalized := parsed.String()
	if len(normalized) > MaxEndpointRunes {
		return ""
	}
	return normalized
}

// Slug turns a label into the stable identifier that names the keychain item.
// Non-ASCII letters are kept as they are: the label is the identity, the slug
// only squeezes out separators.
func Slug(label string) string {
	var output strings.Builder
	dashPending := false
	for _, r := range strings.ToLower(strings.TrimSpace(label)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if dashPending && output.Len() > 0 {
				output.WriteByte('-')
			}
			dashPending = false
			output.WriteRune(r)
		default:
			dashPending = true
		}
	}
	return output.String()
}

// Preview masks a secret for display: enough of both ends to recognize which
// key it is, never enough to use it.
func Preview(secret string) string {
	runes := []rune(strings.TrimSpace(secret))
	if len(runes) <= 6 {
		return "••••"
	}
	return string(runes[:2]) + "••••" + string(runes[len(runes)-4:])
}

// Prepare validates one new entry and returns the stored form. It does not
// check for duplicates: the caller owns the current list.
func Prepare(label, endpoint, secret string) (Entry, error) {
	normalizedLabel := NormalizeLabel(label)
	if normalizedLabel == "" {
		return Entry{}, ErrLabelRequired
	}
	normalizedEndpoint := NormalizeEndpoint(endpoint)
	if normalizedEndpoint == "" {
		return Entry{}, ErrEndpointInvalid
	}
	trimmedSecret := strings.TrimSpace(secret)
	if trimmedSecret == "" {
		if !IsCloudBillingEndpoint(normalizedEndpoint) {
			return Entry{}, ErrSecretRequired
		}
		return Entry{
			ID:       Slug(normalizedLabel),
			Label:    normalizedLabel,
			Endpoint: normalizedEndpoint,
			Preview:  "CLI / Billing",
		}, nil
	}
	if len([]rune(trimmedSecret)) > MaxSecretRunes {
		return Entry{}, ErrSecretTooLong
	}
	return Entry{
		ID:       Slug(normalizedLabel),
		Label:    normalizedLabel,
		Endpoint: normalizedEndpoint,
		Preview:  Preview(trimmedSecret),
	}, nil
}

// NormalizeEntryList cleans a list read back from the settings file, dropping
// entries this build cannot use (empty label, bad endpoint, duplicate id) and
// capping the count.
func NormalizeEntryList(entries []Entry) []Entry {
	if len(entries) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(entries))
	output := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		label := NormalizeLabel(entry.Label)
		endpoint := NormalizeEndpoint(entry.Endpoint)
		id := Slug(label)
		if label == "" || endpoint == "" || id == "" {
			continue
		}
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		output = append(output, Entry{ID: id, Label: label, Endpoint: endpoint, Preview: entry.Preview})
		if len(output) == MaxEntries {
			break
		}
	}
	if len(output) == 0 {
		return nil
	}
	return output
}
