// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetings

import (
	"context"
	"encoding/json/v2"
	"errors"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// SetApp sets up a meeting tool whose transcripts come in with the
// workspace's app at it, or replaces its credentials: admins only. The
// secrets are sealed and never shown again; the webhook secret verifies
// the tool's events. A call provider's app is the connectors module's.
func (s *Service) SetApp(ctx context.Context, tool Tool, in AppInput) (App, error) {
	p, err := RequireAdmin(ctx)
	if err != nil {
		return App{}, err
	}
	if err := s.RefuseInDemo(); err != nil {
		return App{}, err
	}
	if _, err := s.client(tool); err != nil {
		return App{}, err
	}
	a := App{Tool: tool, UpdatedBy: p.UserID, UpdatedAt: s.Now()}
	if a.ClientID, err = NormalizeText("clientId", in.ClientID, 1, 256); err != nil {
		return App{}, err
	}
	secrets := AppSecrets{ClientSecret: strings.TrimSpace(in.ClientSecret), WebhookSecret: strings.TrimSpace(in.WebhookSecret)}
	switch {
	case secrets.ClientSecret == "":
		return App{}, Invalid("clientSecret", "the app's client secret")
	case secrets.WebhookSecret == "":
		return App{}, Invalid("webhookSecret", "the secret token the tool signs its events with")
	}
	plain, err := json.Marshal(secrets)
	if err != nil {
		return App{}, err
	}
	if a.Sealed, err = s.Secrets.Seal(ctx, plain, appBinding(a)...); err != nil {
		return App{}, err
	}
	if err := s.Emit(ctx, AppsChanged(), func(ctx context.Context, tx Store) error { return tx.PutApp(ctx, a) }); err != nil {
		return App{}, err
	}
	s.Record(ctx, audit.MeetingAppSet, "meeting-apps/"+string(tool), map[string]string{"clientId": a.ClientID})
	a.Sealed = nil
	return a, nil
}

// Apps lists the meeting tools set up whose transcripts come in, for
// everyone signed in: channels' owners connect to them. Never a secret.
func (s *Service) Apps(ctx context.Context) ([]App, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return nil, err
	}
	apps, err := s.Store.Apps(ctx)
	for i := range apps {
		apps[i].Sealed = nil
	}
	return apps, err
}

// DeleteApp removes a meeting tool whose transcripts come in, admins
// only; ErrConflict while a channel is connected to it.
func (s *Service) DeleteApp(ctx context.Context, tool Tool) error {
	if _, err := RequireAdmin(ctx); err != nil {
		return err
	}
	if _, err := s.client(tool); err != nil {
		return err
	}
	if err := s.Emit(ctx, AppsChanged(), func(ctx context.Context, tx Store) error { return tx.DeleteApp(ctx, tool) }); err != nil {
		return err
	}
	s.Record(ctx, audit.MeetingAppDeleted, "meeting-apps/"+string(tool), nil)
	return nil
}

// RedirectURL is where a meeting tool sends the browser back after
// a channel's sign-in: the web app's page that finishes it.
func (s *Service) RedirectURL() string {
	return strings.TrimRight(s.PublicURL, "/") + "/meetings/callback"
}

// EventURL is where a tool sends its events (receiveMeetingEvent): a
// tool's app (a Client) or a Follower's subscriptions; empty for a tool
// that sends none.
func (s *Service) EventURL(tool Tool) string {
	_, app := s.Tools[tool]
	if _, follows := s.FollowerOf(tool); !app && !follows {
		return ""
	}
	return strings.TrimRight(s.PublicURL, "/") + "/api/v1/meeting-events/" + string(tool)
}

// client is the client of tool; an unknown tool is invalid input.
func (s *Service) client(tool Tool) (Client, error) {
	c, ok := s.Tools[tool]
	if !ok {
		return nil, Invalid("tool", "a meeting tool whose transcripts come in")
	}
	return c, nil
}

// AppOf is the tool's app with its client and opened secrets;
// ErrInvalidInput when nobody set the tool up.
func (s *Service) AppOf(ctx context.Context, tool Tool) (Client, App, AppSecrets, error) {
	client, err := s.client(tool)
	if err != nil {
		return nil, App{}, AppSecrets{}, err
	}
	a, secrets, err := s.openApp(ctx, tool)
	return client, a, secrets, err
}

// openApp is the tool's app with its opened secrets.
func (s *Service) openApp(ctx context.Context, tool Tool) (App, AppSecrets, error) {
	a, err := s.Store.App(ctx, tool)
	if errors.Is(err, ErrNotFound) {
		return App{}, AppSecrets{}, Invalid("tool", "a meeting tool an admin set up")
	}
	if err != nil {
		return App{}, AppSecrets{}, err
	}
	return s.opened(ctx, a)
}

// opened is a with its secrets opened.
func (s *Service) opened(ctx context.Context, a App) (App, AppSecrets, error) {
	plain, err := s.Secrets.Open(ctx, a.Sealed, appBinding(a)...)
	if err != nil {
		return App{}, AppSecrets{}, err
	}
	var secrets AppSecrets
	err = json.Unmarshal(plain, &secrets)
	return a, secrets, err
}

func appBinding(a App) []string {
	return []string{"meeting-app", string(a.Tool), a.ClientID}
}

// CredentialsOf are the app's client credentials at its tool.
func CredentialsOf(a App, secrets AppSecrets) Credentials {
	return Credentials{ClientID: a.ClientID, ClientSecret: secrets.ClientSecret}
}
