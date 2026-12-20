package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// RevokeGoogleToken sends only the token, to Google's fixed revocation endpoint.
// A refresh token is preferred. An access token can revoke the same grant.
func RevokeGoogleToken(ctx context.Context, token string) error {
	return revokeGoogleToken(ctx, token, nil)
}

func revokeGoogleToken(ctx context.Context, token string, transport http.RoundTripper) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	form := url.Values{"token": {token}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/revoke", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		return errors.New("could not contact Google for revocation")
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusOK {
		return nil
	}
	if response.StatusCode == http.StatusBadRequest {
		var result struct {
			Error string `json:"error"`
		}
		if err := json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&result); err == nil && result.Error == "invalid_token" {
			return nil
		}
	}
	return errors.New("Google did not confirm revocation")
}
