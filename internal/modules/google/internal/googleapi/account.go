// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi

import (
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"

	xoauth2 "golang.org/x/oauth2"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// The scopes that name the account a grant is for in Google's ID token:
// its address, verified (OpenID Connect).
const (
	ScopeOpenID = "openid"
	ScopeEmail  = "email"
)

// issuers are the issuers Google's ID tokens name.
var issuers = []string{"https://accounts.google.com", "accounts.google.com"}

// idClaims are what Aiyori reads of an ID token.
type idClaims struct {
	Issuer   string `json:"iss"`
	Audience string `json:"aud"`
	Subject  string `json:"sub"`
	Email    string `json:"email"`
	Verified bool   `json:"email_verified"`
}

// Account implements google.Provider: the verified address and the
// subject in the ID token of Google's token answer, for clientID and from Google. The
// token came straight from Google's token endpoint over TLS, so its
// signature needs no check (OpenID Connect Core 3.1.3.7); its issuer,
// audience and the address's verification still do.
func (c *Client) Account(t *xoauth2.Token, clientID string) (google.AccountID, error) {
	raw, _ := t.Extra("id_token").(string)
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return google.AccountID{}, errors.New("google: the token answer has no ID token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return google.AccountID{}, errors.New("google: the ID token is no JWT")
	}
	var claims idClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return google.AccountID{}, errors.New("google: the ID token is no JWT")
	}
	switch {
	case !slices.Contains(issuers, claims.Issuer), claims.Audience != clientID:
		return google.AccountID{}, errors.New("google: the ID token is not Google's for this client")
	case claims.Email == "" || !claims.Verified || claims.Subject == "":
		return google.AccountID{}, errors.New("google: the ID token names no verified address or no subject")
	}
	return google.AccountID{Address: connectors.AccountAddress(claims.Email), Subject: claims.Subject}, nil
}
