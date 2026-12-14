// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"context"
	"errors"
	"strings"
)

// A bearer token is what a receiver that takes a request only with
// `Authorization: Bearer <token>` expects (Grok Bot's routines), sent
// beside the signature. Unlike a signing secret it is the receiver's, so
// it cannot be derived: it is sealed (Sealer, SECRETS_KEK) and bound to
// its integration and URL, so neither a copied row nor a URL changed by
// any other path sends it elsewhere.

// maxBearer bounds a token; a JWT fits. maxBearerInput bounds what is
// sent for it, a pasted "Bearer " and whitespace included, as the
// contract's maxLength does.
const (
	maxBearer      = 4096
	maxBearerInput = maxBearer + 16
)

// ErrBearerStale: the token was sealed for another URL of the
// integration; it is not sent until it is set again.
var ErrBearerStale = errors.New("integrations: the bearer token was set for another URL; set it again")

// BearerOutcome is what a change did to a bearer token, for the audit log.
type BearerOutcome string

// The outcomes: kept as it was, set or replaced, removed.
const (
	BearerKept    BearerOutcome = ""
	BearerSet     BearerOutcome = "set"
	BearerRemoved BearerOutcome = "removed"
)

// NormalizeBearer is a token as it is kept: trimmed, without a leading
// "Bearer " a person pasted with it, of visible ASCII without spaces, as
// a header value carries it safely; only "" removes the token, so a
// blank one is refused rather than taken as a removal.
func NormalizeBearer(raw string) (string, error) {
	if len(raw) > maxBearerInput {
		return "", Invalid("bearerToken", "at most 4096 visible ASCII characters without spaces")
	}
	token := strings.TrimSpace(raw)
	if len(token) >= len("Bearer") && strings.EqualFold(token[:len("Bearer")], "Bearer") &&
		(len(token) == len("Bearer") || token[len("Bearer")] == ' ' || token[len("Bearer")] == '\t') {
		token = strings.TrimSpace(token[len("Bearer"):])
	}
	if len(token) > maxBearer || strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return "", Invalid("bearerToken", "at most 4096 visible ASCII characters without spaces")
	}
	if token == "" && raw != "" {
		return "", Invalid("bearerToken", `a token, or "" to remove it`)
	}
	return token, nil
}

// ChangeBearer applies a change of i's bearer token after i got its new
// URL, oldURL the one stored: nil keeps the token, "" removes it, else
// the token is sealed for i's id and URL. A new URL of an integration
// with a token needs it again, or "" (ErrInvalidInput), so a token never
// follows a URL to another receiver; removing the URL removes the token.
func (s *Service) ChangeBearer(ctx context.Context, i *Integration, oldURL string, change *string) (BearerOutcome, error) {
	if change == nil {
		switch {
		case i.Bearer == nil || i.URL == oldURL:
			return BearerKept, nil
		case i.URL == "":
			i.Bearer = nil
			return BearerRemoved, nil
		}
		return BearerKept, Invalid("bearerToken", "give the token again for the new URL, or empty to remove it")
	}
	token, err := NormalizeBearer(*change)
	if err != nil {
		return BearerKept, err
	}
	if token == "" {
		if i.Bearer == nil {
			return BearerKept, nil
		}
		i.Bearer = nil
		return BearerRemoved, nil
	}
	if i.URL == "" {
		return BearerKept, Invalid("bearerToken", "only with a URL")
	}
	sealed, err := s.p.Sealer.Seal(ctx, []byte(token), bearerBinding(*i)...)
	if err != nil {
		return BearerKept, err
	}
	i.Bearer = sealed
	return BearerSet, nil
}

// Authorization is the Authorization header of i's requests, "" when it
// has no token; ErrBearerStale when its token was sealed for another URL.
func (s *Service) Authorization(ctx context.Context, i Integration) (string, error) {
	if i.Bearer == nil {
		return "", nil
	}
	token, err := s.p.Sealer.Open(ctx, i.Bearer, bearerBinding(i)...)
	if err != nil {
		// The cause names no token; a row whose URL changed without a
		// new seal is the one way here.
		return "", ErrBearerStale
	}
	return "Bearer " + string(token), nil
}

// bearerBinding ties a sealed token to its integration and URL.
func bearerBinding(i Integration) []string {
	return []string{"integration-bearer", i.ID.String(), i.URL}
}

// BearerOf is what a new integration's bearer token is for the audit
// log: set, or none.
func BearerOf(i Integration) BearerOutcome {
	if i.Bearer == nil {
		return BearerKept
	}
	return BearerSet
}
