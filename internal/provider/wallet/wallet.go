// Package walletprovider turns the API keys saved in the wallet into a usage
// lane: one row per service, carrying the balance its billing endpoint reports.
package walletprovider

import (
	"context"
	"fmt"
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
const entryTimeout = 8 * time.Second

// Provider reads one balance per saved key.
type Provider struct {
	source *wallet.Source
	state  *model.StateMachine
	group  process.Group[model.UsageSnapshot]
	now    func() time.Time
	probe  func(ctx context.Context, endpoint, secret string) (wallet.Balance, error)
}

// New builds the lane around the live wallet entries.
func New(source *wallet.Source) *Provider {
	return &Provider{
		source: source,
		state:  model.NewStateMachine(),
		now:    time.Now,
		probe: func(ctx context.Context, endpoint, secret string) (wallet.Balance, error) {
			return wallet.Probe(ctx, nil, endpoint, secret)
		},
	}
}

var _ model.Provider = (*Provider)(nil)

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
				switch {
				case err == nil && secret != "":
					entryCtx, cancel := context.WithTimeout(ctx, entryTimeout)
					balance, probeErr := p.probe(entryCtx, entry.Endpoint, secret)
					cancel()
					if probeErr == nil {
						item.amount, item.currency, item.known = balance.Amount, balance.Currency, true
						record.Amount, record.Currency, record.Text, record.Source = balance.Amount, balance.Currency, balance.Text, balance.Source
					} else {
						record.Error = wallet.DescribeBalanceError(probeErr)
					}
				case err != nil:
					record.Error = wallet.DescribeBalanceError(err)
				}
			}
			p.source.RecordBalance(entry.ID, record)
			readings[index] = item
		}()
	}
	wg.Wait()

	total := 0.0
	totalCurrency := ""
	consistent := true
	for _, item := range readings {
		if !item.known {
			continue
		}
		if totalCurrency == "" {
			totalCurrency = item.currency
		} else if !strings.EqualFold(totalCurrency, item.currency) {
			consistent = false
		}
		total += item.amount
	}
	if !consistent {
		total = 0
	}

	for _, item := range readings {
		share := 0.0
		if total > 0 && item.known {
			share = item.amount / total * 100
		}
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
	if total > 0 {
		snapshot.Credits = &model.Credits{Balance: total, Currency: strings.ToUpper(totalCurrency), HasCredits: true}
	}
	return snapshot
}

func (p *Provider) set(status model.ConnectionStatus, code model.ErrorCode, key string) model.ConnectionState {
	state := model.ConnectionState{Status: status, Error: code, ErrorKey: key, Source: model.SourceWebSignIn}
	p.state.Set(state)
	return state
}
