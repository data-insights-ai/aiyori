// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package calls

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/connections"
)

// maxTitle is the longest title of a call, in characters (a card's title
// takes 250).
const maxTitle = 200

// CallInput is a call to create: at which tool (zero: the person's own,
// or the one set up), its title and the thread its card goes into.
type CallInput struct {
	Tool         meetings.Tool
	Title        string
	ThreadRootID uuid.UUID
}

// Posted is a call and the message that carries its card.
type Posted struct {
	Call    meetings.Call
	Message chat.MessageView
}

// CreateCall creates a video call in the caller's name, with their own
// connection at the tool, and posts its card where they write: its title,
// its join link and, as the message's author, who started it. The card
// carries no token. ErrNotConnected when they have not connected their
// account at the tool, or the tool refused it.
func (s *Service) CreateCall(ctx context.Context, channelID uuid.UUID, in CallInput) (Posted, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Posted{}, err
	}
	if err := s.RefuseInDemo(); err != nil {
		return Posted{}, err
	}
	title, err := normalizeTitle(in.Title)
	if err != nil {
		return Posted{}, err
	}
	channel, err := s.callPlace(ctx, channelID, in.ThreadRootID)
	if err != nil {
		return Posted{}, err
	}
	tool, err := s.toolFor(ctx, p.UserID, in.Tool)
	if err != nil {
		return Posted{}, err
	}
	call, followed, err := s.create(ctx, p.UserID, tool, title, channel)
	if err != nil {
		return Posted{}, err
	}
	m, err := s.Chat.Post(ctx, channelID, chat.NewMessage{ThreadRootID: in.ThreadRootID, Cards: []rich.Card{card(call)}})
	if err != nil {
		return Posted{}, err
	}
	if followed {
		// The call stands and its card is posted; only its transcripts are missed.
		if err := s.follow(ctx, p, channelID, call); err != nil {
			s.Logger.LogAttrs(ctx, slog.LevelError, "follow the call", slog.String("channel", channelID.String()), slog.Any("error", err))
		}
	}
	s.Record(ctx, audit.MeetingCallCreated, "channels/"+channelID.String(),
		map[string]string{"tool": string(tool), "messageId": m.ID.String()})
	return Posted{Call: call, Message: m}, nil
}

// create makes the call at the tool with the person's connection, and
// tells whether its transcripts come into the channel. A call that is
// followed needs the Follower's scope in the person's grant: a grant made
// before the app brought transcripts asks to connect again
// (ErrNotConnected), which asks for it once; a person who declined it
// since starts calls that are not followed.
func (s *Service) create(ctx context.Context, userID uuid.UUID, tool meetings.Tool, title string, channel chat.ChannelView) (meetings.Call, bool, error) {
	c, err := s.conns.Connection(ctx, userID, tool, "")
	if err != nil {
		return meetings.Call{}, false, err
	}
	provider, err := s.ProviderOf(tool)
	if err != nil {
		return meetings.Call{}, false, err
	}
	app, follower, followed, err := s.following(ctx, tool, channel)
	if err != nil {
		return meetings.Call{}, false, err
	}
	if followed && !connections.Granted(c, follower.FollowScope()) {
		if c.CreatedAt.Before(app.UpdatedAt) {
			return meetings.Call{}, false, meetings.ErrNotConnected
		}
		followed = false // asked since, and declined: the call goes unfollowed
	}
	access, err := s.conns.Access(ctx, c)
	if err != nil {
		return meetings.Call{}, false, err
	}
	call, err := provider.CreateCall(ctx, meetings.Actor{UserID: userID, Access: access, Account: c.Account}, meetings.CallRequest{Title: title})
	if errors.Is(err, meetings.ErrGrantRefused) {
		// Revoked at the tool since the last refresh: connect again.
		return meetings.Call{}, false, meetings.ErrNotConnected
	}
	call.Tool, call.Account = tool, c.Account
	return call, followed, err
}

// callPlace checks, before anything goes to the tool, that the caller may
// post the call's card there: a member of a conversation that takes new
// messages and whose text the server can read, and in a thread of it
// when one is named.
func (s *Service) callPlace(ctx context.Context, channelID, threadRootID uuid.UUID) (chat.ChannelView, error) {
	c, err := s.Chat.Channel(ctx, channelID)
	if err != nil {
		return c, err
	}
	switch {
	case c.Role == "":
		return c, fmt.Errorf("%w: only a member of the conversation starts a call in it", meetings.ErrForbidden)
	case c.Encrypted:
		return c, meetings.Invalid("channelId", "a conversation that is not end-to-end encrypted")
	case c.Archived():
		return c, fmt.Errorf("%w: the channel is archived", meetings.ErrConflict)
	case c.Deactivated:
		return c, fmt.Errorf("%w: the conversation takes no new messages", meetings.ErrConflict)
	}
	if threadRootID != (uuid.UUID{}) {
		root, err := s.Chat.Message(ctx, threadRootID)
		if err != nil {
			return c, err
		}
		if root.ChannelID != channelID || root.ThreadRootID != (uuid.UUID{}) || root.DeletedAt != nil {
			return c, meetings.Invalid("threadRootId", "a message of the conversation that starts a thread")
		}
	}
	// Chat's own check last: in an announcement channel a reader posts no
	// card, and one in a thread only while readers reply.
	return c, s.Chat.CanPost(ctx, channelID, chat.NewMessage{ThreadRootID: threadRootID})
}

// toolFor is the tool a call is made at: the one asked for, else the
// first set up that the person connected, else the first set up.
func (s *Service) toolFor(ctx context.Context, userID uuid.UUID, asked meetings.Tool) (meetings.Tool, error) {
	if asked != "" {
		_, err := s.ProviderOf(asked)
		return asked, err
	}
	tools, err := s.CallTools(ctx)
	if err != nil {
		return "", err
	}
	if len(tools) == 0 {
		return "", meetings.Invalid("tool", "a meeting tool an admin set up for video calls")
	}
	for _, t := range tools {
		if _, err := s.conns.Connection(ctx, userID, t, ""); err == nil {
			return t, nil
		}
	}
	return tools[0], nil
}

// normalizeTitle is a call's title as one line of plain text, or empty.
func normalizeTitle(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	return meetings.NormalizeText("title", raw, 0, maxTitle)
}

// card is a call's card: its title (the tool's name without one) linking
// to the call, the link itself, and the tool with the dial-in code. It
// holds no prose to translate, so every reader sees the same card.
func card(c meetings.Call) rich.Card {
	title := c.Title
	if title == "" {
		title = c.Tool.Name()
	}
	footer := c.Tool.Name()
	if c.Code != "" {
		footer += " · " + c.Code
	}
	return rich.Card{Title: title, TitleLink: c.URL, Text: "<" + c.URL + ">", Footer: footer}
}
