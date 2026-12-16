// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// visits reports whether the enabled assistant id, which is no member of
// a.Channel, is asked all the same, for the invocations port to decide
// in Open (ADR 0040): the author asks one they may bring into a
// conversation (Addable: the organization's, their own, any for an
// admin), as they could add it to a channel. The port admits it in a
// direct conversation of people as today, in a channel only behind the
// workspace's and the conversation's switches, never for a guest, and it
// then reads within its grant and writes only its answer, while the
// answer is open (chat.Access.Invocations).
func (s Asker) visits(ctx context.Context, a chat.Access, id uuid.UUID) (bool, error) {
	member, err := s.isMember(ctx, a.Channel.ID, id)
	if err != nil || member {
		return false, err
	}
	return s.addable(ctx, id)
}

// posts reports whether the asked assistant id may answer in a's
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
	asked.Ask, asked.Visiting = nil, nil
	return asked
}

// sort puts the assistant id that a message names where it belongs:
// among those asked, a member or one it visits (visits), or as a notice
// to the author of why it is not (disabled, no poster, over the limit, no
// member).
func (s Asker) sort(ctx context.Context, a chat.Access, id uuid.UUID, enabled bool, out *Asked) error {
	if !enabled {
		return s.disabledNotice(ctx, id, out)
	}
	member, err := s.isMember(ctx, a.Channel.ID, id)
	if err != nil {
		return err
	}
	visiting := false
	if !member {
		if visiting, err = s.visits(ctx, a, id); err != nil {
			return err
		}
	}
	if member || visiting {
		posts, err := s.posts(ctx, a, id, out)
		if err != nil || !posts {
			return err
		}
	}
	if (member || visiting) && len(out.Ask) < chat.MaxAssistantMentions {
		out.Ask = append(out.Ask, id)
		if visiting {
			if out.Visiting == nil {
				out.Visiting = map[uuid.UUID]*chat.NotAsked{}
			}
			n := notMember(a, id)
			out.Visiting[id] = &n
		}
		return nil
	}
	return s.enabledNotice(ctx, a, id, member || visiting, out)
}

// external puts the enabled service account id that a message names and
// that is no member among those the invocations port decides on.
func (s Asker) external(ctx context.Context, a chat.Access, id uuid.UUID, enabled bool, out *Asked) error {
	if !enabled {
		return nil
	}
	member, err := s.isMember(ctx, a.Channel.ID, id)
	if err != nil || member {
		return err
	}
	out.External = append(out.External, id)
	return nil
}
