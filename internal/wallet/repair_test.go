package wallet

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// repairClock is a settable clock for deterministic cooldown tests.
type repairClock struct {
	mu sync.Mutex
	at time.Time
}

func newRepairClock(at time.Time) *repairClock {
	return &repairClock{at: at}
}

func (c *repairClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *repairClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.at = c.at.Add(d)
	c.mu.Unlock()
}

// repairRecorder is an extractor that records its calls and answers with a
// fixed result.
type repairRecorder struct {
	mu     sync.Mutex
	calls  int
	bodies []string
	result BalanceProposal
	found  bool
	err    error
}

func (r *repairRecorder) extract(_ context.Context, raw string) (BalanceProposal, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	r.bodies = append(r.bodies, raw)
	return r.result, r.found, r.err
}

func (r *repairRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

func (r *repairRecorder) set(result BalanceProposal, found bool, err error) {
	r.mu.Lock()
	r.result, r.found, r.err = result, found, err
	r.mu.Unlock()
}

func newTestRepairManager(t *testing.T, clock *repairClock, extract RepairExtractor) *RepairManager {
	t.Helper()
	manager := NewRepairManager(extract)
	manager.now = clock.Now
	manager.cooldown = 10 * time.Minute
	return manager
}

func TestParseFailureUnwrapsToNoBalance(t *testing.T) {
	err := NewParseFailure("web-layout-changed", []byte(`{"balance": "12.34"}`))
	if !errors.Is(err, ErrNoBalance) {
		t.Fatalf("errors.Is(%v, ErrNoBalance) = false, want true", err)
	}
	wrapped := fmt.Errorf("probe codebyai: %w", err)
	if !errors.Is(wrapped, ErrNoBalance) {
		t.Fatalf("errors.Is(wrapped, ErrNoBalance) = false, want true")
	}
	var failure *ParseFailureError
	if !errors.As(wrapped, &failure) {
		t.Fatalf("errors.As(wrapped, *ParseFailureError) = false, want true")
	}
	if failure.Reason != "web-layout-changed" {
		t.Fatalf("Reason = %q, want %q", failure.Reason, "web-layout-changed")
	}
}

func TestParseFailureNeverLeaksBodyInError(t *testing.T) {
	const marker = "TOP-SECRET-BALANCE-BODY"
	err := NewParseFailure("api-schema-changed", []byte(`{"secret": "`+marker+`"}`))
	if !strings.Contains(err.Error(), "api-schema-changed") {
		t.Fatalf("Error() = %q, want it to mention the reason", err.Error())
	}
	if strings.Contains(err.Error(), marker) {
		t.Fatalf("Error() leaked the body: %q", err.Error())
	}
}

func TestParseFailureCapsBodyAt64KiB(t *testing.T) {
	big := make([]byte, maxRepairBodyBytes+4096)
	for i := range big {
		big[i] = 'x'
	}
	err := NewParseFailure("web-layout-changed", big)
	var failure *ParseFailureError
	if !errors.As(err, &failure) {
		t.Fatalf("errors.As = false, want a *ParseFailureError")
	}
	if len(failure.Body) != maxRepairBodyBytes {
		t.Fatalf("len(Body) = %d, want %d", len(failure.Body), maxRepairBodyBytes)
	}
	// The body is a copy: mutating the input cannot change what was stored.
	big[0] = 'y'
	if failure.Body[0] != 'x' {
		t.Fatalf("Body aliases the input slice")
	}
}

func TestParseFailureEmptyBodyIsPlainNoBalance(t *testing.T) {
	for _, body := range [][]byte{nil, {}, []byte(" \n\t ")} {
		err := NewParseFailure("web-layout-changed", body)
		if err != ErrNoBalance {
			t.Fatalf("NewParseFailure(%q) = %#v, want ErrNoBalance", body, err)
		}
		if !errors.Is(err, ErrNoBalance) {
			t.Fatalf("errors.Is(err, ErrNoBalance) = false, want true")
		}
	}
}

func TestRepairManagerHappyPath(t *testing.T) {
	start := time.Date(2026, 12, 18, 15, 4, 5, 0, time.UTC)
	clock := newRepairClock(start)
	recorder := &repairRecorder{result: BalanceProposal{Amount: 12.5, Currency: " eur ", Confidence: ""}, found: true}
	manager := newTestRepairManager(t, clock, recorder.extract)

	proposal, ok := manager.Attempt(context.Background(), " entry-1 ", "api-schema-changed", []byte(`{"balance": "12.50", "currency": "EUR"}`))
	if !ok || proposal == nil {
		t.Fatalf("Attempt = (%v, %v), want a proposal", proposal, ok)
	}
	if proposal.Amount != 12.5 {
		t.Fatalf("Amount = %v, want 12.5", proposal.Amount)
	}
	if proposal.Currency != "EUR" {
		t.Fatalf("Currency = %q, want EUR", proposal.Currency)
	}
	if proposal.Confidence != "low" {
		t.Fatalf("Confidence = %q, want the low default", proposal.Confidence)
	}
	if proposal.Reason != "api-schema-changed" {
		t.Fatalf("Reason = %q, want api-schema-changed", proposal.Reason)
	}
	wantStamp := start.UTC().Format(time.RFC3339)
	if proposal.ProposedAt != wantStamp {
		t.Fatalf("ProposedAt = %q, want %q", proposal.ProposedAt, wantStamp)
	}
	if recorder.count() != 1 {
		t.Fatalf("extractor calls = %d, want 1", recorder.count())
	}

	// The returned proposal is a copy: editing it must not poison the cache.
	proposal.Amount = 999
	cached, ok := manager.Attempt(context.Background(), "entry-1", "api-schema-changed", []byte(`{"balance": "12.50", "currency": "EUR"}`))
	if !ok || cached == nil || cached.Amount != 12.5 {
		t.Fatalf("cached proposal = %v, want the original 12.5", cached)
	}
	if recorder.count() != 1 {
		t.Fatalf("extractor calls after cache hit = %d, want 1", recorder.count())
	}
}

func TestRepairManagerSameBodyWithinCooldownUsesCache(t *testing.T) {
	clock := newRepairClock(time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
	recorder := &repairRecorder{result: BalanceProposal{Amount: 3, Currency: "USD"}, found: true}
	manager := newTestRepairManager(t, clock, recorder.extract)
	body := []byte("<html>balance: $3.00</html>")

	if _, ok := manager.Attempt(context.Background(), "entry-1", "web-layout-changed", body); !ok {
		t.Fatalf("first Attempt failed")
	}
	clock.Advance(5 * time.Minute)
	if _, ok := manager.Attempt(context.Background(), "entry-1", "web-layout-changed", body); !ok {
		t.Fatalf("cached Attempt failed")
	}
	if recorder.count() != 1 {
		t.Fatalf("extractor calls = %d, want 1 within the cooldown", recorder.count())
	}
}

func TestRepairManagerChangedBodyBypassesCooldown(t *testing.T) {
	clock := newRepairClock(time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
	recorder := &repairRecorder{result: BalanceProposal{Amount: 1, Currency: "USD"}, found: true}
	manager := newTestRepairManager(t, clock, recorder.extract)

	if _, ok := manager.Attempt(context.Background(), "entry-1", "web-layout-changed", []byte("page v1")); !ok {
		t.Fatalf("first Attempt failed")
	}
	clock.Advance(time.Minute)
	recorder.set(BalanceProposal{Amount: 2, Currency: "USD"}, true, nil)
	proposal, ok := manager.Attempt(context.Background(), "entry-1", "web-layout-changed", []byte("page v2"))
	if !ok || proposal == nil || proposal.Amount != 2 {
		t.Fatalf("Attempt on changed body = (%v, %v), want the fresh proposal", proposal, ok)
	}
	if recorder.count() != 2 {
		t.Fatalf("extractor calls = %d, want 2 after the page changed", recorder.count())
	}
}

func TestRepairManagerExpiredCooldownRetries(t *testing.T) {
	clock := newRepairClock(time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
	recorder := &repairRecorder{result: BalanceProposal{Amount: 1, Currency: "USD"}, found: true}
	manager := newTestRepairManager(t, clock, recorder.extract)
	body := []byte("same page")

	if _, ok := manager.Attempt(context.Background(), "entry-1", "web-layout-changed", body); !ok {
		t.Fatalf("first Attempt failed")
	}
	clock.Advance(10 * time.Minute) // exactly the cooldown: no longer fresh
	if _, ok := manager.Attempt(context.Background(), "entry-1", "web-layout-changed", body); !ok {
		t.Fatalf("Attempt after the cooldown failed")
	}
	if recorder.count() != 2 {
		t.Fatalf("extractor calls = %d, want 2 after the cooldown expired", recorder.count())
	}
}

func TestRepairManagerFailedExtractionIsRateLimited(t *testing.T) {
	cases := []struct {
		name   string
		result BalanceProposal
		found  bool
		err    error
	}{
		{name: "error", found: true, err: errors.New("model unreachable")},
		{name: "not found", found: false},
		{name: "not a number", result: BalanceProposal{Amount: math.NaN()}, found: true},
		{name: "infinite", result: BalanceProposal{Amount: math.Inf(1)}, found: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clock := newRepairClock(time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
			recorder := &repairRecorder{result: tc.result, found: tc.found, err: tc.err}
			manager := newTestRepairManager(t, clock, recorder.extract)
			body := []byte("broken page")

			if proposal, ok := manager.Attempt(context.Background(), "entry-1", "web-layout-changed", body); ok || proposal != nil {
				t.Fatalf("Attempt = (%v, %v), want (nil, false)", proposal, ok)
			}
			clock.Advance(5 * time.Minute)
			if proposal, ok := manager.Attempt(context.Background(), "entry-1", "web-layout-changed", body); ok || proposal != nil {
				t.Fatalf("cached Attempt = (%v, %v), want (nil, false)", proposal, ok)
			}
			if recorder.count() != 1 {
				t.Fatalf("extractor calls = %d, want 1 within the cooldown", recorder.count())
			}
			clock.Advance(6 * time.Minute)
			recorder.set(BalanceProposal{Amount: 7, Currency: "USD"}, true, nil)
			proposal, ok := manager.Attempt(context.Background(), "entry-1", "web-layout-changed", body)
			if !ok || proposal == nil || proposal.Amount != 7 {
				t.Fatalf("Attempt after cooldown = (%v, %v), want a fresh proposal", proposal, ok)
			}
			if recorder.count() != 2 {
				t.Fatalf("extractor calls = %d, want 2 after the cooldown", recorder.count())
			}
		})
	}
}

func TestRepairManagerForgetAllowsImmediateRetry(t *testing.T) {
	clock := newRepairClock(time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
	recorder := &repairRecorder{result: BalanceProposal{Amount: 4, Currency: "USD"}, found: true}
	manager := newTestRepairManager(t, clock, recorder.extract)
	body := []byte("same page")

	if _, ok := manager.Attempt(context.Background(), "entry-1", "web-layout-changed", body); !ok {
		t.Fatalf("first Attempt failed")
	}
	manager.Forget(" entry-1 ")
	if _, ok := manager.Attempt(context.Background(), "entry-1", "web-layout-changed", body); !ok {
		t.Fatalf("Attempt after Forget failed")
	}
	if recorder.count() != 2 {
		t.Fatalf("extractor calls = %d, want 2 after Forget", recorder.count())
	}
}

func TestRepairManagerConcurrentAttemptsRunExtractorOnce(t *testing.T) {
	clock := newRepairClock(time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
	var calls atomic.Int32
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	extract := func(_ context.Context, _ string) (BalanceProposal, bool, error) {
		calls.Add(1)
		started <- struct{}{}
		<-release
		return BalanceProposal{Amount: 9, Currency: "USD", Confidence: "high"}, true, nil
	}
	manager := newTestRepairManager(t, clock, extract)
	body := []byte("shared page")

	const workers = 16
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			manager.Attempt(context.Background(), "entry-1", "web-layout-changed", body)
		}()
	}
	<-started
	time.Sleep(20 * time.Millisecond) // let the other workers pile up behind inFlight
	close(release)
	wg.Wait()

	if got := calls.Load(); got != 1 {
		t.Fatalf("extractor calls = %d, want exactly 1", got)
	}
}

func TestRepairManagerBoundsExtractorContext(t *testing.T) {
	clock := newRepairClock(time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
	var remaining time.Duration
	var hadDeadline bool
	extract := func(ctx context.Context, _ string) (BalanceProposal, bool, error) {
		deadline, ok := ctx.Deadline()
		hadDeadline = ok
		if ok {
			remaining = time.Until(deadline)
		}
		return BalanceProposal{Amount: 1}, true, nil
	}
	manager := newTestRepairManager(t, clock, extract)

	if _, ok := manager.Attempt(context.Background(), "entry-1", "web-layout-changed", []byte("page")); !ok {
		t.Fatalf("Attempt failed")
	}
	if !hadDeadline {
		t.Fatalf("extractor context had no deadline")
	}
	if remaining <= 0 || remaining > repairExtractTimeout {
		t.Fatalf("extractor deadline = %v away, want it bounded by %v", remaining, repairExtractTimeout)
	}

	// A tighter caller deadline wins.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, ok := manager.Attempt(ctx, "entry-2", "web-layout-changed", []byte("page")); !ok {
		t.Fatalf("Attempt with caller deadline failed")
	}
	if remaining > time.Second {
		t.Fatalf("extractor deadline = %v away, want it bounded by the caller's 1s", remaining)
	}
}

func TestRepairManagerRejectsInvalidInput(t *testing.T) {
	clock := newRepairClock(time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
	recorder := &repairRecorder{result: BalanceProposal{Amount: 1}, found: true}
	manager := newTestRepairManager(t, clock, recorder.extract)

	for _, tc := range []struct {
		entryID string
		body    []byte
	}{
		{entryID: "", body: []byte("page")},
		{entryID: "   ", body: []byte("page")},
		{entryID: "entry-1", body: nil},
		{entryID: "entry-1", body: []byte(" \n\t ")},
	} {
		if proposal, ok := manager.Attempt(context.Background(), tc.entryID, "web-layout-changed", tc.body); ok || proposal != nil {
			t.Fatalf("Attempt(%q, %q) = (%v, %v), want (nil, false)", tc.entryID, tc.body, proposal, ok)
		}
	}
	if recorder.count() != 0 {
		t.Fatalf("extractor calls = %d, want 0", recorder.count())
	}

	disabled := newTestRepairManager(t, clock, nil)
	if proposal, ok := disabled.Attempt(context.Background(), "entry-1", "web-layout-changed", []byte("page")); ok || proposal != nil {
		t.Fatalf("disabled Attempt = (%v, %v), want (nil, false)", proposal, ok)
	}
}
