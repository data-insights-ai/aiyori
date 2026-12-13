// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workfiles

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// place is a run's workspace and who acts there: the person who asked,
// as the key they asked with lets them act now (asker), and whether the
// answer is held for them, when it writes nothing others there read.
type place struct {
	workspace   uuid.UUID
	channelID   uuid.UUID
	assistantID uuid.UUID
	replyID     uuid.UUID
	requestedBy uuid.UUID
	asker       identity.Principal
	held        bool
}

// ofRun is the workspace of an answer that still writes, as the api
// granted it (moduletools.granted): its grant exists, lasts, names the
// run's person, and their key still lets them act. Anything else is
// assistant.ErrNotFound: a certificate of the work role reaches a
// workspace only for a run the api started and still grants.
func (s *Service) ofRun(ctx context.Context, runID uuid.UUID) (place, error) {
	run, err := s.p.Runs.Run(ctx, runID)
	if err != nil || run.State != chat.AnswerWriting {
		return place{}, assistant.ErrNotFound
	}
	return s.placeOf(ctx, run.AssistantID, run.ID, run.RequestedBy, true)
}

// ofCommand is the workspace of a command that runs now, under the grant
// of its answer as ofRun, but for its end: the answer waited for the
// command (in the queue up to SANDBOX_MAX_WAIT) past the grant's time,
// so the command's own run, which is running only within its timeout,
// bounds it instead.
func (s *Service) ofCommand(ctx context.Context, sandboxRunID uuid.UUID) (place, error) {
	c, err := s.p.Commands.CommandRunOf(ctx, sandboxRunID)
	if err != nil {
		return place{}, assistant.ErrNotFound
	}
	return s.placeOf(ctx, c.AssistantID, c.ReplyID, c.RequestedBy, false)
}

// placeOf checks the answer's grant and reads the conversation from the
// reply as the person who asked reads it now: its channel and thread, or the
// channel alone for an answer outside a thread (a direct conversation).
func (s *Service) placeOf(ctx context.Context, assistantID, replyID, requestedBy uuid.UUID, lasting bool) (place, error) {
	set, err := s.p.Settings.Settings(ctx, assistantID)
	if err != nil || !set.Workspace {
		return place{}, assistant.ErrNotFound
	}
	g, err := s.p.Grants.ToolGrant(ctx, replyID)
	if err != nil || g.RequestedBy != requestedBy || g.AssistantID != assistantID || lasting && !s.p.Now().Before(g.ExpiresAt) {
		return place{}, assistant.ErrNotFound
	}
	asker, err := s.p.People.PrincipalOf(ctx, g.RequestedBy, g.KeyID)
	if err != nil {
		return place{}, assistant.ErrNotFound
	}
	m, err := s.reply(ctx, asker, assistantID, replyID, g.ChannelID)
	if err != nil {
		return place{}, err
	}
	id, err := s.p.Store.Open(ctx, Conversation{ChannelID: m.ChannelID, ThreadRootID: m.ThreadRootID}, s.p.Now())
	if err != nil {
		return place{}, err
	}
	return place{
		workspace: id, channelID: m.ChannelID, assistantID: assistantID, replyID: replyID, requestedBy: requestedBy,
		asker: asker, held: m.Answer.HeldFor != uuid.UUID{},
	}, nil
}

// reply is the answer as the person who asked reads it now and as its
// assistant does, in the grant's channel: one who left the channel, whose
// key no longer reads it, or an assistant removed from it or gone loses
// the workspace with it (assistant.ErrNotFound).
func (s *Service) reply(ctx context.Context, asker identity.Principal, assistantID, replyID, channelID uuid.UUID) (chat.MessageView, error) {
	reader, err := asker.Doing(identity.ScopeChatRead)
	if err != nil {
		return chat.MessageView{}, assistant.ErrNotFound
	}
	m, err := s.p.Chat.Message(identity.WithPrincipal(ctx, reader), replyID)
	if err != nil || m.Deleted() || m.ChannelID != channelID {
		return chat.MessageView{}, assistant.ErrNotFound
	}
	self, err := s.p.People.PrincipalOf(ctx, assistantID, uuid.UUID{})
	if err != nil {
		return chat.MessageView{}, assistant.ErrNotFound
	}
	if seen, err := s.p.Chat.Message(identity.WithPrincipal(ctx, self), replyID); err != nil || seen.ChannelID != channelID {
		return chat.MessageView{}, assistant.ErrNotFound
	}
	return m, nil
}

// asAssistant is ctx with the assistant's principal as it is now; one
// that is gone or disabled acts as nobody, and chat refuses it.
func (s *Service) asAssistant(ctx context.Context, assistantID uuid.UUID) context.Context {
	p, err := s.p.People.PrincipalOf(ctx, assistantID, uuid.UUID{})
	if err != nil {
		return ctx
	}
	return identity.WithPrincipal(ctx, p)
}
