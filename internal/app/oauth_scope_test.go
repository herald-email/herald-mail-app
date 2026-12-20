package app

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/oauth"
	"golang.org/x/oauth2"
)

func TestOAuthWaitRequestsOnlyTargetService(t *testing.T) {
	t.Setenv("HERALD_GOOGLE_CLIENT_ID", "test-client")
	t.Setenv("HERALD_GOOGLE_CLIENT_SECRET", "test-secret")
	cfg := &config.Config{Sources: []config.SourceConfig{
		{ID: "mail", Kind: "mail", Provider: "gmail", Google: config.GoogleConfig{Email: "other@example.test"}},
		{ID: "calendar", Kind: "calendar", Provider: "google_calendar", Google: config.GoogleConfig{Email: "user@example.test"}},
	}}
	m, err := NewOAuthWaitModelWithOptions("user@example.test", cfg, "", OAuthWaitOptions{SourceIDs: []models.SourceID{"calendar"}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.cancel()
	u, err := url.Parse(m.authURL)
	if err != nil {
		t.Fatal(err)
	}
	got := u.Query().Get("scope")
	if strings.Contains(got, oauth.ScopeGmailModify) || !strings.Contains(got, oauth.ScopeCalendarEvents) {
		t.Errorf("calendar-only authorization requested %q", got)
	}
}

func TestOAuthWaitRejectsExplicitPartialConsentBeforeSaving(t *testing.T) {
	original := exchangeOAuthCodeFn
	defer func() { exchangeOAuthCodeFn = original }()
	const identity = "openid https://www.googleapis.com/auth/userinfo.email "
	for _, tc := range []struct {
		name, granted string
		ok            bool
	}{
		{"partial mail", identity + oauth.ScopeGmailModify, false},
		{"partial calendar", identity + oauth.ScopeCalendarEvents, false},
		{"empty", "", false},
		{"missing identity", oauth.ScopeGmailModify + " " + oauth.ScopeCalendarListReadonly + " " + oauth.ScopeCalendarEvents, false},
		{"full", identity + oauth.ScopeCalendarEvents + " " + oauth.ScopeGmailModify + " " + oauth.ScopeCalendarListReadonly, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exchangeOAuthCodeFn = func(_ context.Context, _, _, _ string) (*oauth2.Token, error) {
				token, err := googleOAuthTokenForTest("user@example.test")
				if err != nil {
					return nil, err
				}
				return token.WithExtra(map[string]any{"scope": tc.granted, "id_token": token.Extra("id_token")}), nil
			}
			cfg := &config.Config{Sources: []config.SourceConfig{
				{ID: "mail", Kind: "mail", Provider: "gmail", Google: config.GoogleConfig{Email: "user@example.test"}},
				{ID: "calendar", Kind: "calendar", Provider: "google_calendar", Google: config.GoogleConfig{Email: "user@example.test"}},
			}}
			m := &OAuthWaitModel{cfg: cfg, email: "user@example.test", sourceIDs: []models.SourceID{"mail", "calendar"}}
			_, cmd := m.Update(oauthCodeReceivedMsg{result: oauth.Result{Code: "test"}})
			msg := cmd()
			_, ok := msg.(OAuthDoneMsg)
			if ok != tc.ok {
				t.Fatalf("got %T, want success=%t", msg, tc.ok)
			}
			if !ok && (cfg.Sources[0].Google.RefreshToken != "" || cfg.Sources[1].Google.RefreshToken != "") {
				t.Error("partial grant was installed")
			}
		})
	}
}
