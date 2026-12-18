package wallet

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
)

const (
	// specLimit bounds a published API description.
	specLimit = 4 << 20
	// maxDiscoveredPaths bounds how many of its paths are tried.
	maxDiscoveredPaths = 6
)

var specBalancePath = regexp.MustCompile(`(?i)balance|credit|wallet`)

type apiSpec struct {
	Servers []struct {
		URL string `json:"url"`
	} `json:"servers"`
	BasePath string                                `json:"basePath"`
	Paths    map[string]map[string]json.RawMessage `json:"paths"`
}

// discoverBalance reads the service's OpenAPI description and asks the GET
// paths that look like a balance, so a service nobody wrote code for still
// shows a figure. Only paths are taken from the description: scheme and host
// always come from the endpoint the user saved, so the key cannot be sent
// anywhere else.
func discoverBalance(ctx context.Context, client *http.Client, endpoint *url.URL, secret string, note func(int)) (Balance, bool) {
	host := strings.ToLower(endpoint.Hostname())
	tried := map[string]bool{}
	for _, root := range []string{endpoint.Path, "", "/v1"} {
		location := path.Join("/", root, "openapi.json")
		if tried[location] {
			continue
		}
		tried[location] = true
		spec, ok := readSpec(ctx, client, url.URL{Scheme: endpoint.Scheme, Host: endpoint.Host, Path: location})
		if !ok {
			continue
		}
		prefix := spec.prefix()
		for _, candidate := range spec.balancePaths() {
			address := url.URL{Scheme: endpoint.Scheme, Host: endpoint.Host, Path: path.Join("/", prefix, candidate)}
			amount, currency, ok, status, _ := probeOne(ctx, client, address.String(), secret, host, genericBalance)
			note(status)
			if ok {
				return reading(amount, currency, "openapi-discovery"), true
			}
		}
		// The first description found is the service's: no point asking for another.
		break
	}
	return Balance{}, false
}

// readSpec fetches one API description. It is public by nature, so the key is
// not sent with the request.
func readSpec(ctx context.Context, client *http.Client, address url.URL) (apiSpec, bool) {
	var spec apiSpec
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
	if err != nil {
		return spec, false
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", probeUserAgent)
	response, err := client.Do(request)
	if err != nil {
		return spec, false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return spec, false
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, specLimit)).Decode(&spec); err != nil {
		return spec, false
	}
	return spec, len(spec.Paths) > 0
}

// prefix is the path every operation of the description hangs from.
func (s apiSpec) prefix() string {
	if len(s.Servers) > 0 {
		if parsed, err := url.Parse(s.Servers[0].URL); err == nil {
			return parsed.Path
		}
	}
	return s.BasePath
}

// balancePaths lists the parameterless GET paths that name a balance, the most
// likely first.
func (s apiSpec) balancePaths() []string {
	var found []string
	for candidate, operations := range s.Paths {
		if _, readable := operations["get"]; !readable || strings.Contains(candidate, "{") || !specBalancePath.MatchString(candidate) {
			continue
		}
		found = append(found, candidate)
	}
	sort.Slice(found, func(i, j int) bool {
		left, right := strings.HasSuffix(found[i], "balance"), strings.HasSuffix(found[j], "balance")
		if left != right {
			return left
		}
		if len(found[i]) != len(found[j]) {
			return len(found[i]) < len(found[j])
		}
		return found[i] < found[j]
	})
	if len(found) > maxDiscoveredPaths {
		found = found[:maxDiscoveredPaths]
	}
	return found
}
