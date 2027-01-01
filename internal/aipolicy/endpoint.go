// Package aipolicy binds AI requests to the exact recipient reviewed in Settings.
package aipolicy

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	Ollama    = "http://localhost:11434"
	OpenAI    = "https://api.openai.com/v1"
	Anthropic = "https://api.anthropic.com"
	Kimi      = "https://api.moonshot.ai/v1"
	Fireworks = "https://api.fireworks.ai/inference/v1"
)

var errEndpoint = errors.New("invalid AI endpoint: use HTTPS or loopback HTTP, without credentials, query or fragment")

// Validate never includes user input in errors. Only literal loopback addresses
// and localhost qualify for HTTP, including on machines using a forward proxy.
func Validate(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || strings.ContainsAny(raw, "?#\\%") ||
		strings.HasSuffix(u.Host, ":") || u.EscapedPath() != u.Path || (u.Path != "" && path.Clean(u.Path) != strings.TrimSuffix(u.Path, "/") && u.Path != "/") {
		return errEndpoint
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return errEndpoint
		}
	}
	if u.Scheme == "https" || u.Scheme == "http" && local(u.Hostname()) {
		return nil
	}
	return errEndpoint
}

func local(host string) bool {
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}

// SameRecipient is deliberately conservative about path, hostname and port.
func SameRecipient(a, b string) bool {
	return Validate(a) == nil && Validate(b) == nil && strings.TrimSuffix(a, "/") == strings.TrimSuffix(b, "/")
}

type transport struct {
	base              *url.URL
	network           *http.Transport
	suppressErrorBody bool
	catalog           bool
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	u := req.URL
	validationURL := *u
	if t.catalog && req.Method == http.MethodGet && t.base != nil &&
		u.Path == strings.TrimSuffix(t.base.Path, "/")+"/models" && u.RawQuery != "" {
		query, err := url.ParseQuery(u.RawQuery)
		if err == nil && len(query) == 1 && (len(query["after"]) == 1 || len(query["after_id"]) == 1) {
			validationURL.RawQuery = ""
			validationURL.ForceQuery = false
		}
	}
	if t.base == nil || u.Scheme != t.base.Scheme || u.Host != t.base.Host ||
		(req.Host != "" && req.Host != u.Host) || !strings.HasPrefix(u.Path, strings.TrimSuffix(t.base.Path, "/")+"/") || Validate(validationURL.String()) != nil {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, errEndpoint
	}
	if err := disableProviderStoredState(req); err != nil {
		return nil, err
	}
	resp, err := t.network.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	// Do not let net/http parse even a malformed, sensitive Location.
	resp.Header.Del("Location")
	if t.suppressErrorBody && resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		resp.Body = http.NoBody
		resp.ContentLength = 0
	}
	return resp, nil
}

func (t *transport) CloseIdleConnections() { t.network.CloseIdleConnections() }

// NewClient also checks the final request, so SDK defaults or environment
// variables cannot substitute a different recipient after consent.
func NewClient(base string, timeout time.Duration, network *http.Transport) *http.Client {
	if network == nil {
		if base, ok := http.DefaultTransport.(*http.Transport); ok {
			network = base.Clone()
		} else {
			network = &http.Transport{Proxy: http.ProxyFromEnvironment}
		}
	}
	tr := &transport{network: network}
	if Validate(base) == nil {
		tr.base, _ = url.Parse(base)
		if local(tr.base.Hostname()) {
			network.Proxy = nil
			// Validate the address actually dialed, even if "localhost" was
			// redefined by name service configuration.
			dialer := &net.Dialer{Timeout: 30 * time.Second, ControlContext: func(_ context.Context, _, address string, _ syscall.RawConn) error {
				host, _, err := net.SplitHostPort(address)
				if err != nil || !net.ParseIP(host).IsLoopback() {
					return errEndpoint
				}
				return nil
			}}
			network.DialContext = dialer.DialContext
		}
	}
	return &http.Client{Timeout: timeout, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// NewCatalogClient permits pagination only for model metadata GET requests.
func NewCatalogClient(base string, timeout time.Duration) *http.Client {
	client := NewClient(base, timeout, nil)
	client.Transport.(*transport).catalog = true
	return client
}

// NewSDKClient suppresses HTTP error bodies before third-party SDKs turn
// them into error strings or use provider messages to switch endpoints.
func NewSDKClient(base string, timeout time.Duration) *http.Client {
	client := NewClient(base, timeout, nil)
	client.Transport.(*transport).suppressErrorBody = true
	return client
}

// RequestError removes URLs, TLS peer data and arbitrary external error text.
func RequestError(err error) error {
	switch {
	case errors.Is(err, errEndpoint):
		return errEndpoint
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return errors.New("AI provider not reachable")
	}
}
