// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity/webauthn/webauthntest"
)

// relyingParty is the passkeys' origin and relying party: the instance's
// PUBLIC_URL and its host.
type relyingParty struct{ origin, id string }

// register accepts the invitation of token with a new passkey, as the
// invitation page does, and returns the account signed in.
func (c *client) register(ctx context.Context, rp relyingParty, token, name string) (*account, error) {
	key, err := webauthntest.New(rp.origin, rp.id)
	if err != nil {
		return nil, err
	}
	var options api.RegistrationOptions
	begin := api.RegistrationOptionsRequest{Token: token, DisplayName: &name, PasskeyName: "load test"}
	beginning := call{op: "beginRegistration", method: http.MethodPost, path: "/registration/options", body: begin, out: &options, patient: true}
	if err := c.do(ctx, beginning); err != nil {
		return nil, err
	}
	answer, err := answered(options.Options, key.Create)
	if err != nil {
		return nil, err
	}
	var user api.User
	var cookies []*http.Cookie
	finish := api.RegistrationRequest{CeremonyId: options.CeremonyId, Credential: answer}
	finishing := call{op: "finishRegistration", method: http.MethodPost, path: "/registration", body: finish, out: &user, cookies: &cookies, patient: true}
	if err := c.do(ctx, finishing); err != nil {
		return nil, err
	}
	a := &account{Email: string(options.Email), ID: user.Id.String()}
	if a.Session, err = sessionOf(cookies); err != nil {
		return nil, err
	}
	return a, a.keep(key)
}

// signIn signs a in again with its passkey.
func (c *client) signIn(ctx context.Context, rp relyingParty, a *account) error {
	key, err := a.keyOf(rp.origin, rp.id)
	if err != nil {
		return err
	}
	var options api.LoginOptions
	if err := c.do(ctx, call{op: "beginLogin", method: http.MethodPost, path: "/login/options", out: &options, patient: true}); err != nil {
		return err
	}
	answer, err := answered(options.Options, key.Get)
	if err != nil {
		return err
	}
	var cookies []*http.Cookie
	finish := api.LoginRequest{CeremonyId: options.CeremonyId, Credential: answer}
	if err := c.do(ctx, call{op: "finishLogin", method: http.MethodPost, path: "/login", body: finish, cookies: &cookies, patient: true}); err != nil {
		return err
	}
	if a.Session, err = sessionOf(cookies); err != nil {
		return err
	}
	return a.keep(key)
}

// signedIn checks a's session and signs in again when it ended.
func (c *client) signedIn(ctx context.Context, rp relyingParty, a *account) error {
	err := c.do(ctx, call{op: "getMe", method: http.MethodGet, path: "/me", session: a.Session, patient: true})
	if statusOf(err) == http.StatusUnauthorized {
		return c.signIn(ctx, rp, a)
	}
	return err
}

// answered is the key's answer to WebAuthn options.
func answered(options api.WebAuthnJSON, answer func([]byte) ([]byte, error)) (api.WebAuthnJSON, error) {
	data, err := json.Marshal(options)
	if err != nil {
		return nil, err
	}
	credential, err := answer(data)
	if err != nil {
		return nil, err
	}
	var out api.WebAuthnJSON
	return out, json.Unmarshal(credential, &out)
}

func sessionOf(cookies []*http.Cookie) (string, error) {
	for _, c := range cookies {
		if c.Name == cookieName && c.Value != "" {
			return c.Value, nil
		}
	}
	return "", errors.New("signed in without a session cookie")
}

// invite invites the people of emails as members, as an admin does under
// Administration, and returns their invitation tokens in the same order.
func (c *client) invite(ctx context.Context, admin *account, emails []string) ([]string, error) {
	req := api.InvitesRequest{Items: make([]api.InviteRequest, len(emails))}
	for i, e := range emails {
		req.Items[i] = api.InviteRequest{Email: e, Role: api.RoleMember}
	}
	var res api.InviteResults
	inviting := call{op: "createInvites", method: http.MethodPost, path: "/invites", body: req, out: &res, session: admin.Session, patient: true}
	if err := c.do(ctx, inviting); err != nil {
		return nil, err
	}
	tokens := make([]string, len(res.Items))
	for i, r := range res.Items {
		if r.Invite == nil || r.Invite.Link == nil {
			return nil, fmt.Errorf("invite %s: %+v (a new address gets a link; an account a mailed recovery)", r.Email, r.Problem)
		}
		token, err := tokenOf(*r.Invite.Link)
		if err != nil {
			return nil, err
		}
		tokens[i] = token
	}
	return tokens, nil
}
