// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages

import (
	"cmp"
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// newMessage is the message the caller posts with in, now, with whether
// its links get no previews (chat.Message.NoPreviews): a relayed copy
// takes what its origin decided, any other the switches as they are now;
// one by an author of a kind that is no person is at least one deep.
func (s *Service) newMessage(ctx context.Context, a chat.Access, kind identity.Kind, in chat.NewMessage, quote chat.Quote) (chat.Message, error) {
	m := chat.Message{
		ID: cmp.Or(in.ID, uuid.NewV7()), ChannelID: a.Channel.ID, AuthorID: a.Caller.UserID, CreatedAt: s.k.Now(),
		ThreadRootID: in.ThreadRootID, AlsoInChannel: in.AlsoInChannel, Quote: quote, Origin: in.Origin, AgentDepth: in.AgentDepth, Persona: in.Persona,
		Automation: in.Automation, Command: in.Command, Answer: chat.Answer{WorkflowRun: in.Run.ID},
		Cards: in.Cards, Priority: in.Priority, NoPreviews: in.NoPreviews,
	}
	var err error
	// An agent's message is at least as deep as its open invocations here.
	if m.AgentDepth, err = s.k.AgentDepth(ctx, kind, m); err != nil {
		return chat.Message{}, err
	}
	if m.Relayed() {
		return m, nil
	}
	m.NoPreviews, err = s.k.PreviewsOff(ctx, a.Channel, m.AuthorID)
	return m, err
}

// previewsGuard is guard that also records, with the edit of m, whether
// its links get no previews. The mark is one way: a message posted or
// edited while a switch was off keeps it, so a link it got then, or one an
// edit adds later, is never fetched by a job or delivery that runs late.
// A relayed copy keeps guard alone: its guard records the origin's
// decision (relayed.Service.EditRelayed).
func (s *Service) previewsGuard(ctx context.Context, a chat.Access, m chat.Message, guard EditGuard) (EditGuard, error) {
	if m.Relayed() {
		return guard, nil
	}
	off, err := s.k.PreviewsOff(ctx, a.Channel, m.AuthorID)
	return func(ctx context.Context, tx chat.Store, locked chat.Message) error {
		if guard != nil {
			if err := guard(ctx, tx, locked); err != nil {
				return err
			}
		}
		return tx.SetNoPreviews(ctx, locked.ID, off || locked.NoPreviews)
	}, err
}
