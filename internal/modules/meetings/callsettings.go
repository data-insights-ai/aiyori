// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetings

import (
	"context"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// CallSettings are what this module keeps of a call provider whose calls'
// transcripts come in (a Follower, Google Meet): where its calls' events
// reach Aiyori (Push; zero while the transcripts do not come in) and the
// service account that posts the transcripts, made with the first topic.
// The provider's OAuth app is the connectors module's (CallApps).
type CallSettings struct {
	Tool      Tool
	Push      Push
	AccountID uuid.UUID
	UpdatedBy uuid.UUID
	UpdatedAt time.Time
}

// Transcripts tells whether the calls' transcripts come in.
func (c CallSettings) Transcripts() bool { return c.Push.Topic != "" }

// CallApps tells whether a call provider's installation app is set up,
// without which nobody creates calls there: the connectors module keeps
// Google's (docs/explanation/connectors.md), and the module's wire answers it with that
// module's service. It checks no caller.
type CallApps interface {
	HasApp(ctx context.Context, tool Tool) (bool, error)
}

// CallSettingsOf are a call provider's settings, admins only; zero but
// for the tool while nobody named a topic.
func (s *Service) CallSettingsOf(ctx context.Context, tool Tool) (CallSettings, error) {
	if _, err := RequireAdmin(ctx); err != nil {
		return CallSettings{}, err
	}
	if _, ok := s.FollowerOf(tool); !ok {
		return CallSettings{}, Invalid("tool", "a meeting tool whose calls' transcripts come in")
	}
	c, err := s.Store.CallSettings(ctx, tool)
	if errors.Is(err, ErrNotFound) {
		return CallSettings{Tool: tool}, nil
	}
	return c, err
}

// SetCallSettings sets where a call provider's events come in, admins
// only: with a Push its calls' transcripts come into the channels they
// were started in, posted by the settings' service account; without
// one, no call is followed any more. A grant made before a topic was
// named asks to connect again at the next call (calls.Service.create).
func (s *Service) SetCallSettings(ctx context.Context, tool Tool, push Push) (CallSettings, error) {
	p, err := RequireAdmin(ctx)
	if err != nil {
		return CallSettings{}, err
	}
	if err := s.RefuseInDemo(); err != nil {
		return CallSettings{}, err
	}
	c := CallSettings{Tool: tool, UpdatedBy: p.UserID, UpdatedAt: s.Now()}
	if c.Push, err = s.pushOf(tool, push); err != nil {
		return CallSettings{}, err
	}
	if err := s.Emit(ctx, AppsChanged(), func(ctx context.Context, tx Store) error { return putCallSettings(ctx, tx, c) }); err != nil {
		return CallSettings{}, err
	}
	if c.AccountID, err = s.postingAccount(ctx, c); err != nil {
		return CallSettings{}, err
	}
	s.Record(ctx, audit.MeetingCallSettingsSet, "meeting-call-settings/"+string(tool), map[string]string{
		"pubsubTopic": c.Push.Topic, "pushServiceAccount": c.Push.Account,
	})
	return c, nil
}

// CallAppChanged follows the change of a call provider's installation
// app, which the connectors module tells (connectors.InstallationAppChanged):
// /meet may have come or gone (module.SlashCommandsChanged); once the
// app went (removed), no call is followed, the settings go and nothing
// posts as their account again. The transcripts posted stay in their
// channels.
func (s *Service) CallAppChanged(ctx context.Context, tool Tool, removed bool) error {
	if _, ok := s.Providers[tool]; !ok {
		return nil
	}
	previous, err := s.Store.CallSettings(ctx, tool)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	err = s.Emit(ctx, Change{Type: module.SlashCommandsChanged}, func(ctx context.Context, tx Store) error {
		if !removed {
			return nil
		}
		if err := errors.Join(tx.DeleteCallsAt(ctx, tool), tx.DeleteCallSettings(ctx, tool)); err != nil {
			return err
		}
		return tx.Emit(ctx, AppsChanged())
	})
	if err != nil || !removed || previous.AccountID == (uuid.UUID{}) {
		return err
	}
	return s.Accounts.DisableIntegrationAccount(ctx, previous.AccountID)
}

// CallScopes are what the calls at tool, and their transcripts, need of
// a person's grant (Provider.Scopes): the google module asks for them at
// every sign-in (google.Service.AskAlso). The transcripts come only with
// the installation's app, whose project holds the Pub/Sub topic, and
// only while a topic is named.
func (s *Service) CallScopes(ctx context.Context, tool Tool, installation bool) ([]string, error) {
	p, err := s.ProviderOf(tool)
	if err != nil {
		return nil, err
	}
	if !installation {
		return p.Scopes(false), nil
	}
	c, err := s.Store.CallSettings(ctx, tool)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	return p.Scopes(c.Transcripts()), nil
}

// pushOf checks where a tool's events come in: both the topic and the
// push subscription's service account, or neither, and only for a tool
// whose calls' transcripts come in, which checks their form
// (Follower.CheckPush).
func (s *Service) pushOf(tool Tool, in Push) (Push, error) {
	f, ok := s.FollowerOf(tool)
	if !ok {
		return Push{}, Invalid("tool", "a meeting tool whose calls' transcripts come in")
	}
	p := Push{Topic: strings.TrimSpace(in.Topic), Account: strings.ToLower(strings.TrimSpace(in.Account))}
	if p == (Push{}) {
		return p, nil
	}
	if p.Topic == "" {
		return Push{}, Invalid("pubsubTopic", "set together with pushServiceAccount")
	}
	if p.Account == "" {
		return Push{}, Invalid("pushServiceAccount", "set together with pubsubTopic")
	}
	if err := f.CheckPush(p); err != nil {
		return Push{}, err
	}
	return p, nil
}

// postingAccount is the service account that posts the transcripts of
// c's calls, made by the admin who first named a topic; zero while none
// come in. Two admins at once make one account each, and the second
// goes.
func (s *Service) postingAccount(ctx context.Context, c CallSettings) (uuid.UUID, error) {
	stored, err := s.Store.CallSettings(ctx, c.Tool)
	if err != nil || stored.AccountID != (uuid.UUID{}) || !c.Transcripts() {
		return stored.AccountID, err
	}
	made, err := s.Accounts.CreateIntegrationAccount(ctx, c.Tool.Name())
	if err != nil {
		return uuid.UUID{}, err
	}
	account, err := s.Store.SetCallAccount(ctx, c.Tool, made.ID)
	if err != nil || account != made.ID {
		err = errors.Join(err, s.Accounts.DisableIntegrationAccount(ctx, made.ID))
	}
	return account, err
}

// putCallSettings stores c; without transcripts no call is followed, so
// none is renewed or imported for nothing.
func putCallSettings(ctx context.Context, tx Store, c CallSettings) error {
	if err := tx.PutCallSettings(ctx, c); err != nil || c.Transcripts() {
		return err
	}
	return tx.DeleteCallsAt(ctx, c.Tool)
}
