package homebase

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/netguard"
)

// Endpoint is a validated hub address.
type Endpoint struct {
	// Base is the hub URL without a trailing slash, for example http://127.0.0.1:4300/hub/v1.
	Base string
	// HostPort is the host and port of Base, the only address the network guard opens.
	HostPort string
}

// ParseEndpoint validates the hub address and token HomeBase passed at start. Both empty means the
// feature is off (enabled false, no error). One of them empty, a URL that is not plain http on a
// loopback host with a port, or one with credentials, a query or a fragment, is an error and the
// feature stays off. The error never contains the token.
func ParseEndpoint(rawURL, token string) (ep Endpoint, enabled bool, err error) {
	if rawURL == "" && token == "" {
		return Endpoint{}, false, nil
	}
	if rawURL == "" || token == "" {
		return Endpoint{}, false, errors.New("HOMEBASE_HUB_URL and HOMEBASE_HUB_TOKEN must both be set")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return Endpoint{}, false, errors.New("HOMEBASE_HUB_URL is not a valid URL")
	}
	switch {
	case u.Scheme != "http":
		return Endpoint{}, false, errors.New("HOMEBASE_HUB_URL must use http")
	case u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "":
		return Endpoint{}, false, errors.New("HOMEBASE_HUB_URL must have no credentials, query or fragment")
	case u.Port() == "":
		return Endpoint{}, false, errors.New("HOMEBASE_HUB_URL must name a port")
	case !netguard.LoopbackHost(u.Hostname()):
		return Endpoint{}, false, errors.New("HOMEBASE_HUB_URL must be on a loopback host")
	}
	return Endpoint{Base: strings.TrimRight(u.String(), "/"), HostPort: strings.ToLower(u.Host)}, true, nil
}

// String is the address without anything secret, for logs.
func (e Endpoint) String() string { return fmt.Sprintf("http://%s", e.HostPort) }
