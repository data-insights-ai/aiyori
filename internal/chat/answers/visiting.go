// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// asks reports whether a message of the caller in a.Channel may ask the
// enabled assistant id: as a member of the conversation, as in every
// channel, or in a direct conversation it visits (visiting).
func (s Asker) asks(ctx context.Context, a chat.Access, id uuid.UUID) (bool, error) {
	member, err := s.isMember(ctx, a.Channel.ID, id)
	if err != nil || member {
		return member, err
	}
	return s.visiting(ctx, a, id)
}

// visiting reports whether a direct conversation asks the assistant id
// although it is no member: a direct conversation's members are fixed, so
// no assistant joins one of people, and its author, a person who is no
// guest, asks one they may bring into a conversation (Addable: the
// organization's, their own, any for an admin), as they could in a
// channel. The assistant then reads the conversation and writes its
// answer only while the answer is open (chat.Access.Answering), with the
// limits, payer and audit of a mention (ADR 0005). A guest asks only
// assistants that are members (ADR 0019).
func (s Asker) visiting(ctx context.Context, a chat.Access, id uuid.UUID) (bool, error) {
	if a.Channel.Kind != chat.KindDirect || a.Caller.Guest() {
		return false, nil
	}
	return s.addable(ctx, id)
}

// posts reports whether the member assistant id may answer in a's
// channel: in an announcement channel only a named poster writes
// (chat.Kernel.AssistantPosts). One that may not is notPoster, told only
// to an author who may see it, as enabledNotice tells.
func (s Asker) posts(ctx context.Context, a chat.Access, id uuid.UUID, out *Asked) (bool, error) {
	err := s.k.AssistantPosts(ctx, a.Channel, id)
	switch {
	case err == nil:
		return true, nil
	case !errors.Is(err, chat.ErrNotPoster):
		return false, err
	}
	visible, err := s.addable(ctx, id)
	if err != nil {
		return false, err
	}
	if visible {
		out.NotAsked = append(out.NotAsked, chat.NotAsked{AssistantID: id, Reason: chat.NotAskedNotPoster})
	}
	return false, nil
}

// switchedOff tells of each assistant asked that it is not asked, as off,
// when the channel's assistant mode is off.
func (asked Asked) switchedOff(c chat.Channel) Asked {
	if c.AssistantMode != chat.AssistantOff {
		return asked
	}
	for _, id := range asked.Ask {
		asked.NotAsked = append(asked.NotAsked, chat.NotAsked{AssistantID: id, Reason: chat.NotAskedOff})
	}
	asked.Ask = nil
	return asked
}

// sort puts the assistant id that a message names where it belongs:
// among those asked, or as a notice to the author of why it is not
// (disabled, no poster, over the limit, no member).
func (s Asker) sort(ctx context.Context, a chat.Access, id uuid.UUID, enabled bool, out *Asked) error {
	if !enabled {
		return s.disabledNotice(ctx, id, out)
	}
	member, err := s.asks(ctx, a, id)
	if err != nil {
		return err
	}
	if member {
		posts, err := s.posts(ctx, a, id, out)
		if err != nil || !posts {
			return err
		}
	}
	if member && len(out.Ask) < chat.MaxAssistantMentions {
		out.Ask = append(out.Ask, id)
		return nil
	}
	return s.enabledNotice(ctx, a, id, member, out)
}
