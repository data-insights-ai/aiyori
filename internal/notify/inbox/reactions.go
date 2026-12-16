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
// people it may see). An entry none of whose reactions count for them any
// more is left out: the next change of its reactions deletes it.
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
	all, err := s.kernel.Conversations().Reactions(ctx, me, messages)
	if err != nil {
		return nil, err
	}
	out := make([]notify.Notification, 0, len(list))
	for _, n := range list {
		if n.Source == notify.SourceReaction {
			counted := notify.Counted(all[n.MessageID], st)
			if len(counted) == 0 {
				continue
			}
			n.Reactions = notify.Summarize(counted)
		}
		out = append(out, n)
	}
	return slices.Clip(out), nil
}
