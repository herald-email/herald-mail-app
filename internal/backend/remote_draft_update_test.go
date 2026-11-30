package backend

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRemoteDraftUpdateCompatibilityAndProviderFailure(t *testing.T) {
	for _, tc := range []struct {
		name        string
		status      int
		unsupported bool
	}{{"old daemon", 404, true}, {"provider failure", 500, false}, {"no provider capability", 200, true}} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/drafts/update" {
					t.Error(r.URL.Path)
				}
				w.WriteHeader(tc.status)
				json.NewEncoder(w).Encode(map[string]any{"error": "failure", "supported": false})
			}))
			defer server.Close()
			b := &RemoteBackend{baseURL: server.URL, httpClient: server.Client()}
			_, _, err := b.UpdateRawDraftForAccount("personal", 42, "DRAFT", []byte("raw"))
			if err == nil || errors.Is(err, ErrDraftUpdateUnsupported) != tc.unsupported {
				t.Fatalf("unexpected error %v", err)
			}
		})
	}
}
