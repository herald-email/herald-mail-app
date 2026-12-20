package oauth

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type revokeTransport func(*http.Request) (*http.Response, error)

func (f revokeTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestGoogleRevokeRequestAndErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		ok     bool
	}{
		{200, "{}", true}, {400, `{"error":"invalid_token"}`, true}, {400, `{"error":"invalid_request"}`, false}, {500, "secret+&", false}, {307, "", false}, {0, "", false},
	} {
		calls := 0
		transport := revokeTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Method != "POST" || r.URL.String() != "https://oauth2.googleapis.com/revoke" || r.PostFormValue("token") != "secret+&" || r.Header.Get("Authorization") != "" {
				t.Error("unexpected revocation request")
			}
			if _, ok := r.Context().Deadline(); !ok {
				t.Error("missing deadline")
			}
			if tc.status == 0 {
				return nil, errors.New("transport secret+&")
			}
			return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {"https://example.test/redirect"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})
		err := revokeGoogleToken(t.Context(), "secret+&", transport)
		if (err == nil) != tc.ok || calls != 1 || err != nil && strings.Contains(err.Error(), "secret") {
			t.Errorf("status=%d err=%v attempts=%d", tc.status, err, calls)
		}
	}
}
