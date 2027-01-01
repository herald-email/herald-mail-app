package aipolicy

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

const maxStoredStateRewrite = 32 << 20

// disableProviderStoredState forces store=false on Chat Completions and
// Responses requests. OpenAI and Fireworks can persist application state when
// store is omitted; Herald does not retrieve those stored objects.
func disableProviderStoredState(req *http.Request) error {
	if req == nil || req.Method != http.MethodPost || req.Body == nil || req.URL == nil {
		return nil
	}
	path := req.URL.Path
	if !strings.HasSuffix(path, "/chat/completions") && !strings.HasSuffix(path, "/responses") {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, maxStoredStateRewrite+1))
	_ = req.Body.Close()
	if err != nil {
		return err
	}
	if len(body) > maxStoredStateRewrite {
		return errEndpoint
	}
	rewritten := body
	var payload map[string]any
	if json.Unmarshal(body, &payload) == nil && payload != nil {
		payload["store"] = false
		if encoded, err := json.Marshal(payload); err == nil {
			rewritten = encoded
		}
	}
	req.Body = io.NopCloser(bytes.NewReader(rewritten))
	req.ContentLength = int64(len(rewritten))
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(rewritten)), nil
	}
	req.Header.Del("Content-Length")
	return nil
}
