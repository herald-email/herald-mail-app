// Package unsubscribe handles user-approved RFC 8058 one-click requests.
package unsubscribe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// Default is shared by the TUI and the daemon. The virtual mail lab supplies
// its own TLS transport without replacing the process-wide HTTP defaults.
var Default = NewSender(&http.Transport{
	DialContext:         dialPublic,
	DisableKeepAlives:   true,
	TLSHandshakeTimeout: 5 * time.Second,
})

type Sender struct{ client *http.Client }

func NewSender(transport http.RoundTripper) *Sender {
	return &Sender{client: &http.Client{
		Transport: transport, Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (s *Sender) Post(ctx context.Context, raw string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, raw, strings.NewReader("List-Unsubscribe=One-Click"))
	if err != nil || req.URL.Scheme != "https" || req.URL.Hostname() == "" || req.URL.User != nil {
		return errors.New("invalid one-click unsubscribe destination")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Transport errors include the full URL, which can carry private tokens.
		return errors.New("one-click unsubscribe request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("unsubscribe returned HTTP %d", resp.StatusCode)
	}
	return nil
}

var sharedSpace = netip.MustParsePrefix("100.64.0.0/10")

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.Zone() == "" && ip.IsGlobalUnicast() && !ip.IsPrivate() && !sharedSpace.Contains(ip)
}

// Resolve once and dial only a validated address. net/http continues to
// verify the TLS certificate against the original hostname.
func dialPublic(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if !publicIP(ip) {
			return nil, errors.New("unsubscribe requires a public address")
		}
	}
	dialer := net.Dialer{Timeout: 4 * time.Second}
	for _, ip := range ips {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("no reachable unsubscribe destination")
}
