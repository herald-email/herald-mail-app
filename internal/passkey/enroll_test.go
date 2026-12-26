package passkey

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestEnrollmentAuthorizationURL(t *testing.T) {
	u, err := url.Parse(authorizationURL("https://auth.example.test/realms/herald", DefaultClientID,
		"http://127.0.0.1:18766/callback", "test-state", "test-verifier", false))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("kc_action") != "webauthn-register-passwordless" || q.Get("prompt") != "login" ||
		q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "test-verifier" ||
		q.Get("scope") != "openid" || q.Get("state") != "test-state" {
		t.Fatal("enrollment request lost reauthentication, PKCE, or minimal scope")
	}
}

func TestEnrollmentCallback(t *testing.T) {
	const issuer = "https://auth.example.test/realms/herald"
	const host = "127.0.0.1:18766"
	for _, tc := range []struct {
		name, host, path, query string
		status                  int
		result, success         bool
	}{
		{"success", host, "/callback", "state=state&iss=" + url.QueryEscape(issuer) + "&kc_action_status=success&code=secret-code", 200, true, true},
		{"wrong state", host, "/callback", "state=wrong&code=secret-code", 400, false, false},
		{"wrong origin", "evil.example.test", "/callback", "state=state", 404, false, false},
		{"wrong path", host, "/other", "state=state", 404, false, false},
		{"wrong issuer", host, "/callback", "state=state&iss=https://evil.example.test&kc_action_status=success&code=secret-code", 400, true, false},
		{"cancelled", host, "/callback", "state=state&iss=" + url.QueryEscape(issuer) + "&kc_action_status=cancelled&code=secret-code", 400, true, false},
		{"duplicate state", host, "/callback", "state=state&state=state", 400, false, false},
		{"duplicate code", host, "/callback", "state=state&iss=" + url.QueryEscape(issuer) + "&kc_action_status=success&code=secret-code&code=second", 400, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			results := make(chan callbackResult, 1)
			h := callbackHandler(host, issuer, "state", false, results)
			request := httptest.NewRequest(http.MethodGet, "http://"+tc.host+tc.path+"?"+tc.query, nil)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, request)
			if w.Code != tc.status || strings.Contains(w.Body.String(), "secret-code") {
				t.Fatalf("unexpected callback status or leaked code: %d", w.Code)
			}
			select {
			case result := <-results:
				if !tc.result || (result.err == nil) != tc.success {
					t.Fatal("unexpected enrollment callback result")
				}
				if tc.success && result.code != "secret-code" {
					t.Fatal("missing authorization code")
				}
			default:
				if tc.result {
					t.Fatal("callback did not report completion")
				}
			}
		})
	}
}

func TestEnrollmentOptionsRejectUnsafeIssuer(t *testing.T) {
	for _, issuer := range []string{"http://auth.example.test", "https://auth.example.test?secret=1", "https://user@auth.example.test", "https://auth.example.test/#fragment"} {
		if _, err := (Options{Issuer: issuer, ClientID: DefaultClientID, Port: DefaultPort}).validate(); err == nil {
			t.Errorf("accepted invalid issuer %q", issuer)
		}
	}
}

func TestVerifyPasskeyDoesNotEnroll(t *testing.T) {
	issuer := "https://auth.example.test/realms/herald"
	host := "127.0.0.1:18766"
	u, err := url.Parse(authorizationURL(issuer, DefaultClientID, "http://"+host+"/callback", "state", "verifier", true))
	if err != nil || u.Query().Get("kc_action") != "" {
		t.Fatal("verification must not register a key")
	}
	results := make(chan callbackResult, 1)
	h := callbackHandler(host, issuer, "state", true, results)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://"+host+"/callback?state=state&iss="+url.QueryEscape(issuer)+"&code=test", nil))
	if w.Code != http.StatusOK || (<-results).err != nil {
		t.Fatal("verification callback was rejected")
	}
}

func TestEnrollmentBrowserCommand(t *testing.T) {
	target := authorizationURL("https://auth.example.test/realms/herald", DefaultClientID,
		"http://127.0.0.1:18766/callback", "state", "verifier", false)
	for _, bad := range []string{"--args", "http://auth.example.test", "https://user@auth.example.test", "file:///tmp/example", "https://auth.example.test/other"} {
		if _, err := browserCommand(t.Context(), "darwin", "", bad); err == nil {
			t.Errorf("accepted invalid enrollment destination %q", bad)
		}
	}
	for _, bad := range []string{" --args", "Safari\n", "  "} {
		if _, err := browserCommand(t.Context(), "darwin", bad, target); err == nil {
			t.Errorf("accepted invalid browser %q", bad)
		}
	}
	for _, tc := range []struct {
		os, browser string
		want        []string
	}{
		{"darwin", "Google Chrome", []string{"open", "-a", "Google Chrome", target}},
		{"darwin", "", []string{"open", target}},
		{"linux", "", []string{"xdg-open", target}},
		{"windows", "", []string{"rundll32", "url.dll,FileProtocolHandler", target}},
	} {
		cmd, err := browserCommand(t.Context(), tc.os, tc.browser, target)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(cmd.Args, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.os, cmd.Args, tc.want)
		}
	}
}
