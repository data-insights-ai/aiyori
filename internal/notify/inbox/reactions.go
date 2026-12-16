// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package inbox

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// withReactions fills in what each entry about reactions shows, as the
// person may see the reactions now (notify.Counted, and for a guest only
// people it may see). An entry is left out when none of its reactions
// count for them any more, when they may no longer hear of its
// conversation (they left it, or were removed), and, should one outlive
// the change that deletes it, when they turned reactions off or muted the
// conversation: no reactor is shown that the person may not learn of.
func (s *Service) withReactions(ctx context.Context, me uuid.UUID, list []notify.Notification) ([]notify.Notification, error) {
	var messages []notify.MessageIn
	for _, n := range list {
		if n.Source == notify.SourceReaction {
			messages = append(messages, notify.MessageIn{ChannelID: n.ChannelID, MessageID: n.MessageID})
		}
	}
	if len(messages) == 0 {
		return list, nil
	}
	st, err := s.kernel.SettingsOf(ctx, me)
	if err != nil {
		return nil, err
	}
	shown, err := s.reactionPlaces(ctx, me, messages)
	if err != nil {
		return nil, err
	}
	all, err := s.kernel.Conversations().Reactions(ctx, me, messages)
	if err != nil {
		return nil, err
	}
	out := make([]notify.Notification, 0, len(list))
	for _, n := range list {
		if n.Source == notify.SourceReaction {
			counted := notify.Counted(all[n.MessageID], st)
			if len(counted) == 0 || !shown[n.ChannelID] || st.Reactions == notify.ReactionsOff {
				continue
			}
			n.Reactions = notify.Summarize(counted)
		}
		out = append(out, n)
	}
	return slices.Clip(out), nil
}

// reactionPlaces says of each conversation of the messages whether its
// entries about reactions show: the person may still hear of it, and has
// not muted it. One lookup per conversation, which an Activity of many
// entries shares.
func (s *Service) reactionPlaces(ctx context.Context, me uuid.UUID, messages []notify.MessageIn) (map[uuid.UUID]bool, error) {
	overrides, err := s.kernel.Store().ChannelSettingsOfUser(ctx, me)
	if err != nil {
		return nil, err
	}
	muted := map[uuid.UUID]bool{}
	for _, c := range overrides {
		muted[c.ChannelID] = c.Muted
	}
	out := map[uuid.UUID]bool{}
	for _, m := range messages {
		if _, done := out[m.ChannelID]; done {
			continue
		}
		reachable, err := s.kernel.Conversations().Reachable(ctx, m.ChannelID, []uuid.UUID{me})
		if err != nil {
			return nil, err
		}
		out[m.ChannelID] = len(reachable) == 1 && !muted[m.ChannelID]
	}
	return out, nil
}
