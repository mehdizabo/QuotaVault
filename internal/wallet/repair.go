package wallet

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"strings"
	"sync"
	"time"
)

// maxRepairBodyBytes caps the response body kept for a repair attempt: enough
// to hand a page to the AI extractor, never enough to grow without bound.
const maxRepairBodyBytes = 64 << 10

// repairExtractTimeout bounds one AI extraction when the caller has no tighter
// deadline: a slow model must not hold a refresh tick hostage.
const repairExtractTimeout = 25 * time.Second

// defaultRepairCooldown is how long a body is remembered before the extractor
// is asked about it again. Refresh ticks arrive far more often than a page
// changes, so the same bytes are never sent to the model twice in a row.
const defaultRepairCooldown = 10 * time.Minute

// ParseFailureError reports that a WebView page or API document answered but
// its shape was not the one the parser knows. It unwraps to ErrNoBalance so
// every existing caller keeps treating it as "no balance".
type ParseFailureError struct {
	Reason string // e.g. "web-layout-changed" or "api-schema-changed"
	Body   []byte // capped at maxRepairBodyBytes
}

// Error is deliberately short: the body may hold account data and must never
// travel back through an error string.
func (e *ParseFailureError) Error() string {
	base := "wallet: could not parse the balance response"
	if e == nil {
		return base
	}
	reason := strings.TrimSpace(e.Reason)
	if reason == "" {
		return base
	}
	return base + " (" + reason + ")"
}

// Unwrap keeps errors.Is(err, ErrNoBalance) true for every caller and test.
func (e *ParseFailureError) Unwrap() error {
	return ErrNoBalance
}

// NewParseFailure builds a parse failure carrying a capped copy of the body.
// An empty body is just ErrNoBalance: there is nothing to repair.
func NewParseFailure(reason string, body []byte) error {
	if len(bytes.TrimSpace(body)) == 0 {
		return ErrNoBalance
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "unparsed-balance"
	}
	if len(body) > maxRepairBodyBytes {
		body = body[:maxRepairBodyBytes]
	}
	copied := make([]byte, len(body))
	copy(copied, body)
	return &ParseFailureError{Reason: reason, Body: copied}
}

// BalanceProposal is what the AI extractor suggests for a body the parsers
// could not read. It is a proposal only: the user confirms it.
type BalanceProposal struct {
	Amount     float64 `json:"amount"`
	Currency   string  `json:"currency"`
	Confidence string  `json:"confidence"`
	Note       string  `json:"note,omitempty"`
	ModelUsed  string  `json:"modelUsed,omitempty"`
	SourceUsed string  `json:"sourceUsed,omitempty"`
	Reason     string  `json:"reason,omitempty"`
	ProposedAt string  `json:"proposedAt,omitempty"`
}

// RepairExtractor reads a balance out of raw text. The wailsapp caller backs
// it with aiassistant.ExtractBalance, which runs local sanitization first.
// found is false when the text holds no balance; err reports a failed run.
type RepairExtractor func(ctx context.Context, rawText string) (BalanceProposal, bool, error)

// repairState is what one entry remembers between attempts.
type repairState struct {
	lastHash      string
	lastAttemptAt time.Time
	lastProposal  *BalanceProposal
	inFlight      bool
}

// RepairManager rate-limits and caches AI repair attempts per entry. It is
// safe for concurrent use.
type RepairManager struct {
	mu       sync.Mutex
	extract  RepairExtractor
	now      func() time.Time
	cooldown time.Duration
	entries  map[string]*repairState
}

// NewRepairManager returns a usable manager. A nil extractor disables it:
// Attempt answers (nil, false) without doing anything.
func NewRepairManager(extract RepairExtractor) *RepairManager {
	return &RepairManager{
		extract:  extract,
		now:      time.Now,
		cooldown: defaultRepairCooldown,
		entries:  make(map[string]*repairState),
	}
}

// Attempt proposes a balance for a body the parsers could not read. The same
// body is never sent to the extractor twice within the cooldown, and a changed
// body bypasses it immediately. A concurrent call for the same entry never
// starts a second extraction.
func (m *RepairManager) Attempt(ctx context.Context, entryID, reason string, body []byte) (*BalanceProposal, bool) {
	if m == nil || m.extract == nil {
		return nil, false
	}
	entryID = strings.TrimSpace(entryID)
	if entryID == "" || len(bytes.TrimSpace(body)) == 0 {
		return nil, false
	}
	hash := repairHash(body)

	m.mu.Lock()
	if m.entries == nil {
		m.entries = make(map[string]*repairState)
	}
	state := m.entries[entryID]
	if state == nil {
		state = &repairState{}
		m.entries[entryID] = state
	}
	now := m.now()
	if state.inFlight {
		var cached *BalanceProposal
		if state.lastHash == hash {
			cached = state.lastProposal.clone()
		}
		m.mu.Unlock()
		return cached, cached != nil
	}
	if state.lastHash == hash && now.Sub(state.lastAttemptAt) < m.cooldown {
		cached := state.lastProposal.clone()
		m.mu.Unlock()
		return cached, cached != nil
	}
	state.inFlight = true
	state.lastHash = hash
	m.mu.Unlock()

	extractCtx, cancel := repairContext(ctx)
	proposal, found, err := m.extract(extractCtx, string(body))
	cancel()

	m.mu.Lock()
	defer m.mu.Unlock()
	state.inFlight = false
	state.lastAttemptAt = m.now()
	if err != nil || !found || math.IsNaN(proposal.Amount) || math.IsInf(proposal.Amount, 0) {
		// Remember the failure for this body so a broken page is not retried
		// on every tick.
		state.lastProposal = nil
		return nil, false
	}
	proposal.Currency = strings.ToUpper(strings.TrimSpace(proposal.Currency))
	if proposal.Currency == "" {
		proposal.Currency = "USD"
	}
	proposal.Confidence = strings.TrimSpace(proposal.Confidence)
	if proposal.Confidence == "" {
		proposal.Confidence = "low"
	}
	proposal.Reason = strings.TrimSpace(reason)
	proposal.ProposedAt = state.lastAttemptAt.UTC().Format(time.RFC3339)
	state.lastProposal = &proposal
	return proposal.clone(), true
}

// Forget drops what an entry remembered, so the next attempt runs at once.
// It is called when the user confirms or deletes the entry.
func (m *RepairManager) Forget(entryID string) {
	if m == nil {
		return
	}
	entryID = strings.TrimSpace(entryID)
	if entryID == "" {
		return
	}
	m.mu.Lock()
	delete(m.entries, entryID)
	m.mu.Unlock()
}

// Dismiss clears the pending proposal for an entry while keeping its content
// hash and cooldown timestamp, so the same unparsed page does not immediately
// re-propose on the next refresh tick.
func (m *RepairManager) Dismiss(entryID string) {
	if m == nil {
		return
	}
	entryID = strings.TrimSpace(entryID)
	if entryID == "" {
		return
	}
	m.mu.Lock()
	if state, ok := m.entries[entryID]; ok {
		state.lastProposal = nil
		state.lastAttemptAt = m.now()
	}
	m.mu.Unlock()
}

func (p *BalanceProposal) clone() *BalanceProposal {
	if p == nil {
		return nil
	}
	copied := *p
	return &copied
}

func repairHash(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// repairContext bounds an extraction to repairExtractTimeout unless the caller
// already asked for something shorter.
func repairContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= repairExtractTimeout {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, repairExtractTimeout)
}
