// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package push receives what Google publishes to the organization's
// Pub/Sub topic, pushed to Aiyori: the push request's OIDC token checked
// against Google's keys, the audience and the push subscription's service
// account (Verifier), the message read from the push envelope (Decode),
// and handed to the part it is for (Router). Meet's Workspace Events
// come through it, and Gmail's users.watch notifications are to come
// through the same topic, subscription and endpoint, each a Route of
// their own.
package push

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/bds421/rho-kit/security/v2/jwtutil"
)

// CertsURL is where Google publishes the keys its OIDC tokens are signed
// with.
const CertsURL = "https://www.googleapis.com/oauth2/v3/certs"

// issuers are the two ways Google writes its OIDC tokens' issuer.
var issuers = map[string]bool{"https://accounts.google.com": true, "accounts.google.com": true}

// ErrUnverified: the push request's token is missing, not Google's, for
// another audience, expired or not of the expected service account.
var ErrUnverified = errors.New("push: the request is not Google's push")

// Keys are Google's OIDC keys for tokens whose audience is audience (the
// push endpoint's URL, Pub/Sub's default audience), fetched through h
// and refreshed while their Run runs.
func Keys(h *http.Client, audience string) *jwtutil.Provider {
	return jwtutil.NewProvider(CertsURL, h, 0, options(audience)...) // every 10 minutes, within jwtutil's hour of staleness
}

// KeysOf is Keys pinned to a key set, for tests.
func KeysOf(set *jwtutil.KeySet, audience string) *jwtutil.Provider {
	return jwtutil.NewProviderWithKeySet(set, options(audience)...)
}

// options check the audience and read the token's email; the issuer is
// checked against both of Google's spellings after (Verifier.Verify).
func options(audience string) []jwtutil.ProviderOption {
	return []jwtutil.ProviderOption{jwtutil.WithAllowAnyIssuer(), jwtutil.WithExpectedAudience(audience), jwtutil.WithStringClaims("email")}
}

// Verifier checks push requests with Google's keys.
type Verifier struct{ keys *jwtutil.Provider }

// NewVerifier checks with keys (Keys).
func NewVerifier(keys *jwtutil.Provider) Verifier { return Verifier{keys: keys} }

// Verify checks a push request's Authorization header at now: a Google
// OIDC token, signed with Google's keys, for the audience, issued by
// Google to a service account with its email verified, which it returns.
// Anything else is ErrUnverified. It reads nothing but the request, so a
// stranger's request costs no database read; SentBy then checks the
// account.
func (v Verifier) Verify(ctx context.Context, authorization string, now time.Time) (string, error) {
	token, ok := strings.CutPrefix(authorization, "Bearer ")
	if !ok || token == "" {
		return "", ErrUnverified
	}
	claims, err := v.keys.VerifyContext(ctx, token, now)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnverified, err)
	}
	email, _ := claims.StringClaim("email")
	if !issuers[claims.Issuer] || email == "" || !emailVerified(token) {
		return "", ErrUnverified
	}
	return email, nil
}

// SentBy checks that email, which Verify returned, is account, the push
// subscription's service account; ErrUnverified when not or when none
// is set up.
func SentBy(email, account string) error {
	if account == "" || !strings.EqualFold(email, account) {
		return ErrUnverified
	}
	return nil
}

// emailVerified reads email_verified, a boolean the key set does not
// read, from the token it verified.
func emailVerified(token string) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	var c struct {
		EmailVerified bool `json:"email_verified"`
	}
	return json.Unmarshal(raw, &c) == nil && c.EmailVerified
}

// Message is a Pub/Sub message as a push delivers it.
type Message struct {
	ID           string
	Data         []byte
	Attributes   map[string]string
	PublishTime  time.Time
	Subscription string
}

// envelope is a push request's body (the wrapped format).
type envelope struct {
	Message struct {
		Data        []byte            `json:"data"`
		Attributes  map[string]string `json:"attributes"`
		MessageID   string            `json:"messageId"`
		PublishTime time.Time         `json:"publishTime"`
	} `json:"message"`
	Subscription string `json:"subscription"`
}

// Decode reads a push request's body.
func Decode(body []byte) (Message, error) {
	var e envelope
	if err := json.Unmarshal(body, &e); err != nil {
		return Message{}, fmt.Errorf("not a Pub/Sub push: %w", err)
	}
	if e.Message.MessageID == "" {
		return Message{}, errors.New("not a Pub/Sub push: no message id")
	}
	return Message{
		ID: e.Message.MessageID, Data: e.Message.Data, Attributes: e.Message.Attributes, PublishTime: e.Message.PublishTime, Subscription: e.Subscription,
	}, nil
}

// Type is the CloudEvents type of a Workspace Events message; empty for
// another publisher's, such as Gmail's.
func (m Message) Type() string { return m.Attributes["ce-type"] }

// Subject is the CloudEvents subject: the resource the event is about.
func (m Message) Subject() string { return m.Attributes["ce-subject"] }

// Handler takes a message a Route matched. An error asks Pub/Sub to
// deliver it again later.
type Handler func(ctx context.Context, m Message) error

// Route hands the messages Match accepts to Handle.
type Route struct {
	Match  func(Message) bool
	Handle Handler
}

// CloudEvent matches the Workspace Events messages of type typ.
func CloudEvent(typ string) func(Message) bool {
	return func(m Message) bool { return m.Type() == typ }
}

// Router hands each message to the first route that matches; a message
// no route takes (an event of a kind nobody asked for, a subscription's
// lifecycle event) is acknowledged and dropped.
type Router []Route

// Handle routes m.
func (r Router) Handle(ctx context.Context, m Message) error {
	for _, route := range r {
		if route.Match(m) {
			return route.Handle(ctx, m)
		}
	}
	return nil
}
