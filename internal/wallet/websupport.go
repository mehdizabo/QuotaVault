package wallet

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// ErrSignInRequired means the service shows the balance only on its website and
// there is no live session for it in the app.
var ErrSignInRequired = errors.New("wallet: sign in to the service to read the balance")

// WebSupport describes a service that has no balance API: the figure is read
// from its website with the session the user opens inside the app. The saved
// API key is never sent there.
type WebSupport struct {
	ID         string
	SignInURL  string
	BalanceURL string

	hosts      []string
	signedPath *regexp.Regexp
	field      string
}

// webSupports lists the services read through their website. Each one also
// needs its hosts in the security package's sign-in and fetch allowlists.
var webSupports = []WebSupport{{
	ID:         "codebyai",
	SignInURL:  "https://www.codebyai.net/login?callbackUrl=%2Fdashboard",
	BalanceURL: "https://www.codebyai.net/api/user/profile",
	hosts:      []string{"codebyai.net", "www.codebyai.net"},
	signedPath: regexp.MustCompile(`^(/[a-z]{2})?/dashboard(/|$)`),
	field:      "balance",
}}

// WebSupportFor finds the web support of the service behind an endpoint.
func WebSupportFor(endpoint string) (WebSupport, bool) {
	parsed, err := url.Parse(NormalizeEndpoint(endpoint))
	if err != nil {
		return WebSupport{}, false
	}
	for _, support := range webSupports {
		if support.serves(parsed.Hostname()) {
			return support, true
		}
	}
	return WebSupport{}, false
}

func (s WebSupport) serves(host string) bool {
	return slices.Contains(s.hosts, strings.ToLower(host))
}

// SignedIn reports whether the sign-in window reached a page only a signed-in
// user gets, which is when it can close.
func (s WebSupport) SignedIn(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && parsed.Scheme == "https" && s.serves(parsed.Hostname()) && s.signedPath.MatchString(parsed.Path)
}

// Page is what the signed-in browser got back for the balance address.
type Page struct {
	Status int
	Body   []byte
	// Challenged is set when an anti-bot check answered instead of the service.
	Challenged bool
}

// PageReader fetches a support's balance address with its saved web session.
type PageReader func(context.Context, WebSupport) (Page, error)

// Read turns the page into a balance.
func (s WebSupport) Read(page Page) (Balance, error) {
	switch {
	case page.Challenged:
		return Balance{}, ErrUnreachable
	case page.Status == http.StatusUnauthorized || page.Status == http.StatusForbidden:
		return Balance{}, ErrSignInRequired
	case page.Status != 0 && (page.Status < 200 || page.Status >= 300):
		return Balance{}, ErrUnreachable
	}
	doc, ok := decodeObject(page.Body)
	if !ok {
		return Balance{}, NewParseFailure("web-layout-changed", page.Body)
	}
	amount, ok := numberOf(doc[s.field])
	if !ok || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return Balance{}, NewParseFailure("web-layout-changed", page.Body)
	}
	return reading(amount, "USD", s.ID+"-web"), nil
}

// Prober reads one entry's balance: through the service's API with the saved
// key, or through the signed-in browser for a service that has no such API.
type Prober struct {
	Web PageReader
}

// Probe reads the balance behind an endpoint.
func (p Prober) Probe(ctx context.Context, endpoint, secret string) (Balance, error) {
	support, ok := WebSupportFor(endpoint)
	if !ok {
		return Probe(ctx, nil, endpoint, secret)
	}
	if p.Web == nil {
		return Balance{}, ErrSignInRequired
	}
	page, err := p.Web(ctx, support)
	if err != nil {
		return Balance{}, err
	}
	return support.Read(page)
}
