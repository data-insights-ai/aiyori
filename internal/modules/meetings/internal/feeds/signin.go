// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package feeds

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/v2"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/grants"
)

// SignInTTL is how long a sign-in waits for the tool's answer
// (oauth2.WithConnectorStateTTL).
const SignInTTL = 10 * time.Minute

// SignInStart names the feed to make: a channel, a tool, and its settings.
type SignInStart struct {
	ChannelID uuid.UUID
	Tool      meetings.Tool
	meetings.FeedSettings
}

// SignInAnswer is what the tool sent back to the web app's page: the
// state, the code or an error, and the issuer the tool names (RFC 9207).
type SignInAnswer struct {
	State string
	Code  string
	Iss   string
	Error string
}

// signIn is what a pending sign-in keeps beside rho-kit's state and PKCE
// verifier: the feed it makes. It holds no token.
type signIn struct {
	ChannelID   uuid.UUID     `json:"channel"`
	Tool        meetings.Tool `json:"tool"`
	AssistantID uuid.UUID     `json:"assistant,omitzero"`
	MeetingID   string        `json:"meeting,omitempty"`
}

// signInBinding binds a sign-in to the user and browser session that
// started it: an answer brought to another is refused.
func signInBinding(p identity.Principal) string {
	return p.UserID.String() + " " + p.SessionID.String()
}

// StartSignIn begins connecting a channel to an account at a meeting
// tool, from a browser session of one of its owners or an admin: it
// creates access, so no key starts it (ADR 0009). It returns the URL the
// browser goes to (rho-kit's Connector: the code flow with PKCE S256).
func (s *Service) StartSignIn(ctx context.Context, in SignInStart) (string, error) {
	p, err := meetings.SessionCaller(ctx)
	if err != nil {
		return "", err
	}
	if err := s.RefuseInDemo(); err != nil {
		return "", err
	}
	if err := s.feedTarget(ctx, in.ChannelID, in.FeedSettings); err != nil {
		return "", err
	}
	client, a, secrets, err := s.AppOf(ctx, in.Tool)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(signIn{ChannelID: in.ChannelID, Tool: in.Tool, AssistantID: in.AssistantID, MeetingID: in.MeetingID})
	if err != nil {
		return "", err
	}
	return s.OAuth.Start(ctx, oauth2.ConnectStart{
		Provider: client.OAuth(meetings.CredentialsOf(a, secrets), s.RedirectURL()), Binding: signInBinding(p), Data: string(data),
	})
}

// FinishSignIn checks the answer against its sign-in, once, from the
// browser session that started it, exchanges the code, and makes the
// feed: its account joins the channel, its tokens are sealed. A forged or
// replayed answer connects nothing.
func (s *Service) FinishSignIn(ctx context.Context, in SignInAnswer) (meetings.Feed, error) {
	p, err := meetings.SessionCaller(ctx)
	if err != nil {
		return meetings.Feed{}, err
	}
	var si signIn
	var client meetings.Client
	done, err := s.OAuth.Finish(ctx, signInBinding(p), oauth2.Answer{State: in.State, Code: in.Code, Iss: in.Iss, Error: in.Error},
		func(ctx context.Context, data string) (oauth2.Provider, error) {
			if err := json.Unmarshal([]byte(data), &si); err != nil {
				return oauth2.Provider{}, err
			}
			if err := s.feedTarget(ctx, si.ChannelID, meetings.FeedSettings{AssistantID: si.AssistantID, MeetingID: si.MeetingID}); err != nil {
				return oauth2.Provider{}, err
			}
			c, a, secrets, err := s.AppOf(ctx, si.Tool)
			if err != nil {
				return oauth2.Provider{}, err
			}
			client = c
			return c.OAuth(meetings.CredentialsOf(a, secrets), s.RedirectURL()), nil
		})
	switch {
	case errors.Is(err, oauth2.ErrStateNotFound), errors.Is(err, oauth2.ErrStateMismatch), errors.Is(err, oauth2.ErrProviderError),
		errors.Is(err, oauth2.ErrIssuerMismatch), errors.Is(err, oauth2.ErrCodeExchange):
		// The person sees only ErrSignIn; the log names the check, the
		// tool's error and its issuer, never the code or the state.
		s.Logger.LogAttrs(ctx, slog.LevelWarn, "meeting feed sign-in failed", slog.String("tool", string(si.Tool)), slog.Any("error", err),
			slog.String("providerError", in.Error), slog.String("iss", in.Iss))
		return meetings.Feed{}, meetings.ErrSignIn
	case err != nil:
		return meetings.Feed{}, err
	}
	tokens := grants.TokensOf(done.Token)
	user, err := client.User(ctx, tokens.Access)
	if err != nil {
		return meetings.Feed{}, fmt.Errorf("%w: the meeting tool did not name the account", meetings.ErrUnavailable)
	}
	f := meetings.Feed{
		ID: uuid.NewV7(), ChannelID: si.ChannelID, Tool: si.Tool, AssistantID: si.AssistantID, MeetingID: si.MeetingID,
		RemoteUserID: user, CreatedBy: p.UserID, CreatedAt: s.Now(),
	}
	return s.createFeed(ctx, f, tokens)
}

// createFeed gives the feed its account in the channel, seals its tokens
// and stores it; a failure disables the account again.
func (s *Service) createFeed(ctx context.Context, f meetings.Feed, tokens meetings.Tokens) (meetings.Feed, error) {
	if err := s.sealTokens(ctx, &f, tokens); err != nil {
		return meetings.Feed{}, err
	}
	account, err := s.Accounts.CreateIntegrationAccount(ctx, f.Tool.Name())
	if err != nil {
		return meetings.Feed{}, err
	}
	f.AccountID = account.ID
	if _, err := s.Chat.AddMember(ctx, f.ChannelID, f.AccountID); err != nil {
		return meetings.Feed{}, errors.Join(err, s.DropAccount(ctx, f, s.Chat.RemoveMember))
	}
	if err := s.Emit(ctx, meetings.FeedsChanged(f.ChannelID), func(ctx context.Context, tx meetings.Store) error { return tx.InsertFeed(ctx, f) }); err != nil {
		return meetings.Feed{}, errors.Join(err, s.DropAccount(ctx, f, s.Chat.RemoveMember))
	}
	s.recordFeed(ctx, audit.MeetingFeedConnected, f)
	f.Sealed = nil
	return f, nil
}

// feedTarget checks that the caller manages the channel, that it is not
// archived, and the settings: an assistant that is a member of it, and a
// meeting written as tools write them.
func (s *Service) feedTarget(ctx context.Context, channelID uuid.UUID, in meetings.FeedSettings) error {
	c, err := s.ManageChannel(ctx, channelID)
	if err != nil {
		return err
	}
	if c.Archived() {
		return fmt.Errorf("%w: the channel is archived", meetings.ErrConflict)
	}
	if in.MeetingID != "" && !meetings.MeetingRef.MatchString(in.MeetingID) {
		return meetings.Invalid("meetingId", "a meeting's ID or an instance's UUID")
	}
	if in.AssistantID == (uuid.UUID{}) {
		return nil
	}
	return s.channelAssistant(ctx, channelID, in.AssistantID)
}

// channelAssistant checks that id is an assistant and a member of the
// channel.
func (s *Service) channelAssistant(ctx context.Context, channelID, id uuid.UUID) error {
	kinds, err := s.Kinds.Kinds(ctx, []uuid.UUID{id})
	if err != nil {
		return err
	}
	members, err := s.Chat.Members(ctx, channelID)
	if err != nil {
		return err
	}
	for _, m := range members {
		if m.UserID == id && kinds[id] == identity.KindAssistant {
			return nil
		}
	}
	return meetings.Invalid("assistantId", "an assistant that is a member of the channel")
}

// sealTokens seals tokens into f, bound to the feed.
func (s *Service) sealTokens(ctx context.Context, f *meetings.Feed, t meetings.Tokens) error {
	kept, err := s.grants.Seal(ctx, t, feedBinding(*f))
	if err != nil {
		return err
	}
	f.Sealed, f.ExpiresAt, f.RefreshedAt, f.RefusedAt = kept.Sealed, kept.ExpiresAt, kept.RefreshedAt, nil
	return nil
}

func feedBinding(f meetings.Feed) []string {
	return []string{"meeting-feed", f.ID.String(), string(f.Tool), f.ChannelID.String()}
}

// recordFeed notes a change to f by ids.
func (s *Service) recordFeed(ctx context.Context, action audit.Action, f meetings.Feed) {
	details := map[string]string{"channelId": f.ChannelID.String(), "tool": string(f.Tool), "account": f.AccountID.String()}
	if f.AssistantID != (uuid.UUID{}) {
		details["assistantId"] = f.AssistantID.String()
	}
	s.Record(ctx, action, "meeting-feeds/"+f.ID.String(), details)
}
