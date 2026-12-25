package ai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/herald-email/herald-mail-app/internal/aicheck"
	"github.com/herald-email/herald-mail-app/internal/aipolicy"
)

// ProbeModel exercises the real provider protocol on a throwaway client.
// The caller cannot supply prompt data. Neither replies nor raw provider
// errors (which can contain credentials) are returned to the panel.
// The duration includes request and response processing, but excludes
// client setup. Invalid settings that prevent a request return zero.
func ProbeModel(ctx context.Context, source aicheck.ModelSource, model string, embedding bool) (time.Duration, error) {
	if strings.TrimSpace(model) == "" {
		return 0, errors.New("Choose a model")
	}
	if source.Provider != "ollama" && strings.TrimSpace(source.APIKey) == "" {
		return 0, errors.New("API key required")
	}
	var client AIClient
	var httpClient *http.Client
	switch source.Provider {
	case "openai":
		c := NewOpenAICompatClient(source.APIKey, source.Endpoint, model)
		client, httpClient = c, c.client
	case "ollama":
		c := New(source.Endpoint, model)
		if tr, ok := c.client.Transport.(*http.Transport); ok {
			defer tr.CloseIdleConnections()
		}
		client, httpClient = c, c.client
	case "claude", "anthropic":
		if embedding {
			return 0, ErrEmbeddingNotSupported
		}
		c := NewClaudeClient(source.APIKey, model)
		c.baseURL = strings.TrimSuffix(source.Endpoint, "/v1")
		c.client = aipolicy.NewClient(c.baseURL, 30*time.Second, nil)
		client, httpClient = c, c.client
	default:
		return 0, errors.New("Unsupported provider")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	probe := &probeTransport{ctx: ctx, base: httpClient.Transport}
	if probe.base == nil {
		probe.base = http.DefaultTransport
	}
	httpClient.Transport = probe
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	var err error
	var valid bool
	start := time.Now()
	if embedding {
		client.SetEmbeddingModel(model)
		var vector []float32
		vector, err = client.Embed("Connection test")
		valid = len(vector) > 0
	} else {
		var reply string
		reply, err = client.Chat([]ChatMessage{{Role: "user", Content: "Reply with OK."}})
		valid = strings.TrimSpace(reply) != ""
	}
	elapsed := time.Since(start)
	if ctx.Err() != nil {
		return elapsed, ctx.Err()
	}
	if err == nil && valid {
		return elapsed, nil
	}
	return elapsed, probe.failure()
}

func (probe *probeTransport) failure() error {
	switch probe.status {
	case 0:
		return errors.New("Cannot connect. Check endpoint")
	case 401, 403:
		return fmt.Errorf("Check API key or access (%d)", probe.status)
	case 404:
		return errors.New("Check model or endpoint (404)")
	case 400, 422:
		return fmt.Errorf("Check model support (%d)", probe.status)
	case 429:
		return errors.New("Rate limit or quota (429)")
	case http.StatusOK:
		return errors.New("Invalid or empty model response")
	default:
		return fmt.Errorf("Request failed (HTTP %d)", probe.status)
	}
}

// Chat and Embed do not take contexts. Scope cancellation and response
// limits to this single probe, including Ollama's fallback embedding route.
type probeTransport struct {
	ctx    context.Context
	base   http.RoundTripper
	status int
}

func (p *probeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	p.status = 0
	resp, err := p.base.RoundTrip(req.WithContext(p.ctx))
	if err != nil {
		return nil, err
	}
	p.status = resp.StatusCode
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.LimitReader(resp.Body, 1<<20), resp.Body}
	return resp, nil
}
