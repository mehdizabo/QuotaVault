// Package walletprovider turns the API keys saved in the wallet into a usage
// lane: one row per service, carrying the balance its billing endpoint reports.
package walletprovider

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/model"
	"github.com/mehdizabo/QuotaVault/internal/process"
	"github.com/mehdizabo/QuotaVault/internal/wallet"
)

// ProviderID is the lane id this provider serves.
const ProviderID = model.ProviderWallet

// entryTimeout bounds one service: a slow endpoint must not hold the lane.
// It stays under the refresh deadline and leaves room for the spec lookup that
// follows the known billing paths.
const entryTimeout = 11 * time.Second

// Provider reads one balance per saved key.
type Provider struct {
	source *wallet.Source
	state  *model.StateMachine
	group  process.Group[model.UsageSnapshot]
	now    func() time.Time
	probe  func(ctx context.Context, endpoint, secret string) (wallet.Balance, error)
	repair *wallet.RepairManager
}

// New builds the lane around the live wallet entries.
func New(source *wallet.Source) *Provider {
	return &Provider{
		source: source,
		state:  model.NewStateMachine(),
		now:    time.Now,
		probe:  wallet.Prober{}.Probe,
	}
}

var _ model.Provider = (*Provider)(nil)

// SetWebReader lets services without a balance API be read through the app's
// browser. Call it before the first refresh.
func (p *Provider) SetWebReader(reader wallet.PageReader) {
	p.probe = wallet.Prober{Web: reader}.Probe
}

// SetRepairManager wires an optional AI self-healing balance proposer invoked
// when a deterministic WebView or API parser fails on a healthy response.
// Proposals are never saved automatically; the user must confirm them.
func (p *Provider) SetRepairManager(repair *wallet.RepairManager) {
	p.repair = repair
}

// Inspect reports the lane as connected as soon as a key is saved: there is
// nothing to sign in to beyond the wallet itself.
func (p *Provider) Inspect(context.Context) model.ConnectionState {
	if len(p.source.Entries()) == 0 {
		return p.set(model.StatusLoggedOut, model.ErrNotLoggedIn, "error.not_logged_in")
	}
	return p.set(model.StatusConnected, model.ErrNone, "")
}

// Refresh reads every saved key's balance. A service that does not answer
// keeps its row without a figure instead of failing the whole lane.
func (p *Provider) Refresh(ctx context.Context) (model.UsageSnapshot, error) {
	entries := p.source.Entries()
	if len(entries) == 0 {
		p.set(model.StatusLoggedOut, model.ErrNotLoggedIn, "error.not_logged_in")
		return model.UsageSnapshot{}, model.SafeError{Code: model.ErrNotLoggedIn, Key: "error.not_logged_in"}
	}
	snapshot, err := p.group.Do(ctx, func() (model.UsageSnapshot, error) {
		return p.read(ctx, entries), nil
	})
	if err != nil {
		p.set(model.StatusError, model.ErrTimeout, "error.timeout")
		return model.UsageSnapshot{}, model.SafeError{Code: model.ErrTimeout, Key: "error.timeout"}
	}
	p.set(model.StatusConnected, model.ErrNone, "")
	return snapshot, nil
}

// Reconnect re-reads through the same saved keys: there is no credential to
// re-resolve beyond the wallet entry itself.
func (p *Provider) Reconnect(ctx context.Context) (model.UsageSnapshot, error) {
	return p.Refresh(ctx)
}

// Close releases the lane.
func (p *Provider) Close() error {
	p.set(model.StatusClosed, model.ErrNone, "")
	return nil
}

// read probes every entry and lays the results out as one row each: the label
// carries the figure and the meter its share of the wallet, because a usage row
// has no money column of its own.
func (p *Provider) read(ctx context.Context, entries []wallet.Entry) model.UsageSnapshot {
	store := p.source.Store()
	snapshot := model.UsageSnapshot{Provider: ProviderID, FetchedAt: p.now().UTC()}

	type reading struct {
		id       string
		label    string
		amount   float64
		currency string
		known    bool
	}
	readings := make([]reading, len(entries))
	var wg sync.WaitGroup
	for index, entry := range entries {
		index, entry := index, entry
		wg.Add(1)
		go func() {
			defer wg.Done()
			item := reading{id: entry.ID, label: entry.Label}
			record := wallet.BalanceState{CheckedAt: p.now().UTC()}
			if store != nil {
				secret, err := store.Load(entry.ID)
				canProbeKeyless := wallet.IsCloudBillingEndpoint(entry.Endpoint)
				switch {
				case (err == nil && secret != "") || (canProbeKeyless && (err == nil || errors.Is(err, wallet.ErrNotFound))):
					entryCtx, cancel := context.WithTimeout(ctx, entryTimeout)
					balance, probeErr := p.probe(entryCtx, entry.Endpoint, secret)
					cancel()
					if probeErr == nil {
						item.amount, item.currency, item.known = balance.Amount, balance.Currency, true
						record.Amount, record.Currency, record.Text, record.Source = balance.Amount, balance.Currency, balance.Text, balance.Source
					} else {
						if p.repair != nil {
							var pf *wallet.ParseFailureError
							if errors.As(probeErr, &pf) {
								if proposal, ok := p.repair.Attempt(ctx, entry.ID, pf.Reason, pf.Body); ok {
									record.Proposal = proposal
								}
							}
						}
						if manual, ok := p.source.ManualBalance(entry.ID); ok {
							item.amount, item.currency, item.known = manual.Amount, manual.Currency, true
							record.Amount = manual.Amount
							record.Currency = manual.Currency
							record.Text = wallet.FormatMoney(manual.Amount, manual.Currency)
							record.Source = manual.Source
							if record.Source == "" {
								record.Source = "ai-verified"
							}
						} else {
							record.Error = wallet.DescribeBalanceError(probeErr)
							record.SignIn = errors.Is(probeErr, wallet.ErrSignInRequired)
						}
					}
				case err != nil:
					if manual, ok := p.source.ManualBalance(entry.ID); ok {
						item.amount, item.currency, item.known = manual.Amount, manual.Currency, true
						record.Amount = manual.Amount
						record.Currency = manual.Currency
						record.Text = wallet.FormatMoney(manual.Amount, manual.Currency)
						record.Source = manual.Source
					} else {
						record.Error = wallet.DescribeBalanceError(err)
					}
				}
			} else if manual, ok := p.source.ManualBalance(entry.ID); ok {
				item.amount, item.currency, item.known = manual.Amount, manual.Currency, true
				record.Amount = manual.Amount
				record.Currency = manual.Currency
				record.Text = wallet.FormatMoney(manual.Amount, manual.Currency)
				record.Source = manual.Source
			}
			p.source.RecordBalance(entry.ID, record)
			readings[index] = item
		}()
	}
	wg.Wait()

	// The wallet total is always in USD: entries already in USD are summed as
	// is, anything else (EUR, CNY, GBP...) is converted with the ECB rates. A
	// row keeps its own currency in the label, but its meter share is computed
	// on the USD equivalent so mixed-currency proportions stay accurate.
	allUSD := true
	anyKnown := false
	for _, item := range readings {
		if !item.known {
			continue
		}
		anyKnown = true
		if !isUSD(item.currency) {
			allUSD = false
		}
	}

	usd := make([]float64, len(readings))
	totalUSD := 0.0
	converted := true
	if anyKnown {
		for index, item := range readings {
			if !item.known {
				continue
			}
			value := item.amount
			if !allUSD {
				var ok bool
				value, ok = wallet.ConvertToUSD(ctx, item.amount, item.currency)
				if !ok {
					converted = false
					continue
				}
			}
			usd[index] = value
			totalUSD += value
		}
	}
	if !converted {
		totalUSD = 0
	}
	if !allUSD && totalUSD > 0 {
		totalUSD = math.Round(totalUSD*100) / 100
	}

	for index, item := range readings {
		share := 0.0
		if totalUSD > 0 && item.known {
			share = usd[index] / totalUSD * 100
		}
		share = math.Max(0, math.Min(100, share))
		label := item.label
		if item.known {
			label = fmt.Sprintf("%s %s", item.label, wallet.FormatMoney(item.amount, item.currency))
		}
		used, remaining := model.PercentPair(100-share, true)
		snapshot.Limits = append(snapshot.Limits, model.UsageLimit{
			ID:               item.id,
			Label:            label,
			UsedPercent:      used,
			RemainingPercent: remaining,
			UsageUnknown:     !item.known,
		})
	}
	if totalUSD > 0 {
		snapshot.Credits = &model.Credits{Balance: totalUSD, Currency: "USD", HasCredits: true}
	}
	return snapshot
}

// isUSD reports whether a currency is dollars: the wallet renders an empty
// currency as dollars too.
func isUSD(currency string) bool {
	code := strings.ToUpper(strings.TrimSpace(currency))
	return code == "" || code == "USD"
}

func (p *Provider) set(status model.ConnectionStatus, code model.ErrorCode, key string) model.ConnectionState {
	state := model.ConnectionState{Status: status, Error: code, ErrorKey: key, Source: model.SourceWebSignIn}
	p.state.Set(state)
	return state
}
