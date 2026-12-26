// Package passkey starts Keycloak's passwordless credential enrollment in a
// browser, with a short-lived loopback callback and no Herald mail permissions.
package passkey

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const DefaultClientID = "herald-enrollment"
const DefaultPort = 18766

type Options struct {
	Issuer   string
	ClientID string
	Port     int
	Browser  string // optional macOS application name
	Verify   bool   // authenticate with a saved passkey without registering another
}

type callbackResult struct {
	code string
	err  error
}

func randomURLToken() (string, error) {
	var data [32]byte
	if _, err := rand.Read(data[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data[:]), nil
}

func (o Options) validate() (string, error) {
	u, err := url.Parse(o.Issuer)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" {
		return "", errors.New("issuer must be an absolute HTTPS Keycloak realm URL")
	}
	if strings.TrimSpace(o.ClientID) == "" || o.Port < 1 || o.Port > 65535 {
		return "", errors.New("enrollment client ID and a valid callback port are required")
	}
	if o.Browser != "" && runtime.GOOS != "darwin" {
		return "", errors.New("choosing a browser application is supported on macOS")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func authorizationURL(issuer, clientID, redirect, state, verifier string, verify bool) string {
	digest := sha256.Sum256([]byte(verifier))
	query := url.Values{
		"client_id": {clientID}, "redirect_uri": {redirect}, "response_type": {"code"},
		"scope": {"openid"}, "state": {state}, "code_challenge_method": {"S256"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(digest[:])},
		"prompt":         {"login"}, "max_age": {"0"},
	}
	if !verify {
		query.Set("kc_action", "webauthn-register-passwordless")
	}
	return issuer + "/protocol/openid-connect/auth?" + query.Encode()
}

func callbackHandler(host, issuer, state string, verify bool, result chan<- callbackResult) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Method != http.MethodGet || r.Host != host || r.URL.Path != "/callback" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		if len(q["state"]) != 1 || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
			http.Error(w, "Invalid enrollment state.", http.StatusBadRequest)
			return
		}
		var response callbackResult
		switch {
		case len(q["iss"]) != 1 || q.Get("iss") != issuer:
			response.err = errors.New("enrollment callback issuer mismatch")
		case q.Get("error") != "" || (!verify && (len(q["kc_action_status"]) != 1 || q.Get("kc_action_status") != "success")):
			response.err = errors.New("passkey enrollment did not complete")
		case len(q["code"]) != 1 || q.Get("code") == "" || len(q.Get("code")) > 16384:
			response.err = errors.New("enrollment callback did not include a valid authorization code")
		default:
			response.code = q.Get("code")
		}
		select {
		case result <- response:
			if response.err != nil {
				http.Error(w, "Enrollment was not completed. Return to Herald.", http.StatusBadRequest)
				return
			}
			fmt.Fprintln(w, "Passkey confirmation received. Return to Herald.")
		default:
			http.Error(w, "Enrollment already completed.", http.StatusConflict)
		}
	})
}

func exchangeCode(ctx context.Context, issuer, clientID, redirect, code, verifier string) error {
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {clientID},
		"redirect_uri": {redirect}, "code": {code}, "code_verifier": {verifier}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, issuer+"/protocol/openid-connect/token", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("could not confirm enrollment with the issuer")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("could not confirm enrollment (issuer HTTP %d)", resp.StatusCode)
	}
	var token struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&token); err != nil ||
		token.AccessToken == "" || !strings.EqualFold(token.TokenType, "Bearer") {
		return errors.New("issuer returned an invalid enrollment confirmation")
	}
	// No token is saved, printed, or used for mailbox access.
	return nil
}

// browserCommand builds an argument vector only. The issuer supplies no
// executable or flags, and the browser name is one macOS application argument.
func browserCommand(ctx context.Context, platform, browser, target string) (*exec.Cmd, error) {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.Fragment != "" || !strings.HasSuffix(u.Path, "/protocol/openid-connect/auth") {
		return nil, errors.New("expected an HTTPS enrollment authorization URL")
	}
	switch platform {
	case "darwin":
		if browser != "" {
			if strings.TrimSpace(browser) == "" || strings.HasPrefix(strings.TrimSpace(browser), "-") || strings.ContainsAny(browser, "\x00\r\n") {
				return nil, errors.New("expected a browser application name")
			}
			return exec.CommandContext(ctx, "open", "-a", browser, target), nil // #nosec G204 -- Fixed launcher, validated app name and HTTPS URL in separate arguments.
		}
		return exec.CommandContext(ctx, "open", target), nil // #nosec G204 -- The only argument is a validated HTTPS authorization URL.
	case "windows":
		return exec.CommandContext(ctx, "rundll32", "url.dll,FileProtocolHandler", target), nil // #nosec G204 -- Fixed handler with one validated HTTPS URL.
	default:
		return exec.CommandContext(ctx, "xdg-open", target), nil // #nosec G204 -- The only argument is a validated HTTPS authorization URL.
	}
}

func openBrowser(ctx context.Context, browser, target string) error {
	cmd, err := browserCommand(ctx, runtime.GOOS, browser, target)
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return errors.New("could not open the browser for passkey enrollment")
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// Enroll authenticates an existing owner and requests a new passwordless
// credential. The identity provider and authenticator perform WebAuthn.
func Enroll(ctx context.Context, o Options) error {
	issuer, err := o.validate()
	if err != nil {
		return err
	}
	state, err := randomURLToken()
	if err != nil {
		return err
	}
	verifier, err := randomURLToken()
	if err != nil {
		return err
	}
	host := net.JoinHostPort("127.0.0.1", strconv.Itoa(o.Port))
	redirect := "http://" + host + "/callback"
	listener, err := net.Listen("tcp4", host)
	if err != nil {
		return errors.New("could not bind the registered loopback enrollment callback")
	}
	defer listener.Close()
	result := make(chan callbackResult, 1)
	server := &http.Server{
		Handler:           callbackHandler(host, issuer, state, o.Verify, result),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 5 * time.Second,
		WriteTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 8192,
	}
	defer server.Close()
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Serve(listener) }()
	if err := openBrowser(ctx, o.Browser, authorizationURL(issuer, o.ClientID, redirect, state, verifier, o.Verify)); err != nil {
		return err
	}
	select {
	case response := <-result:
		if response.err != nil {
			return response.err
		}
		return exchangeCode(ctx, issuer, o.ClientID, redirect, response.code, verifier)
	case err := <-serverErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return errors.New("local enrollment callback stopped")
		}
		return err
	case <-ctx.Done():
		return errors.New("passkey enrollment was cancelled or timed out")
	}
}

func Run(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("enroll-passkey", flag.ContinueOnError)
	fs.SetOutput(out)
	o := Options{}
	fs.StringVar(&o.Issuer, "issuer", "", "HTTPS Keycloak realm issuer")
	fs.StringVar(&o.ClientID, "client-id", DefaultClientID, "Enrollment-only OAuth client ID")
	fs.IntVar(&o.Port, "port", DefaultPort, "Registered loopback callback port")
	fs.StringVar(&o.Browser, "browser", "", "Browser application name (macOS)")
	fs.BoolVar(&o.Verify, "verify", false, "Test an existing passkey without adding a credential")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected enrollment arguments")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if o.Verify {
		fmt.Fprintln(out, "Choose the existing passkey you want to verify.")
	} else {
		fmt.Fprintln(out, "Authenticate with your existing passkey, then choose where to save the new credential (1Password or a FIDO2 hardware key).")
	}
	if err := Enroll(ctx, o); err != nil {
		return err
	}
	if o.Verify {
		fmt.Fprintln(out, "Passkey sign-in confirmed.")
	} else {
		fmt.Fprintln(out, "Passkey enrollment confirmed. Keep your existing passkey as a recovery option.")
	}
	return nil
}
