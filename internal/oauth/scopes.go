package oauth

import (
	"errors"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/config"
	"golang.org/x/oauth2"
)

var ErrPartialConsent = errors.New("Google did not grant all permissions for the selected services")

// ValidateGoogleScopes is checked before the token reaches validation or
// storage. RFC 6749 section 5.1 permits omission for an unchanged scope set.
func ValidateGoogleScopes(token *oauth2.Token, sources []config.SourceConfig) error {
	if token == nil {
		return ErrPartialConsent
	}
	raw := token.Extra("scope")
	if raw == nil {
		return nil
	}
	value, ok := raw.(string)
	if !ok {
		return ErrPartialConsent
	}
	granted := map[string]bool{}
	for _, scope := range strings.Fields(value) {
		if scope == "https://www.googleapis.com/auth/userinfo.email" {
			scope = ScopeEmail
		}
		granted[scope] = true
	}
	for _, scope := range ScopesForSources(sources) {
		if !granted[scope] {
			return ErrPartialConsent
		}
	}
	return nil
}
