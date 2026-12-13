// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// recordChanges posts a system message per change from before to after
// that a channel's readers see in Mattermost and Slack too: its name,
// topic and description, and archiving it. by made the change.
func recordChanges(ctx context.Context, tx Store, by uuid.UUID, before, after chat.Channel, at time.Time) error {
	var changes []chat.System
	for _, text := range []struct {
		kind     chat.SystemKind
		from, to string
	}{
		{chat.SystemRenamed, before.Name, after.Name},
		{chat.SystemTopic, before.Topic, after.Topic},
		{chat.SystemDescription, before.Description, after.Description},
	} {
		if text.from != text.to {
			changes = append(changes, chat.System{Kind: text.kind, From: text.from, To: text.to})
		}
	}
	switch {
	case !before.Archived() && after.Archived():
		changes = append(changes, chat.System{Kind: chat.SystemArchived})
	case before.Archived() && !after.Archived():
		changes = append(changes, chat.System{Kind: chat.SystemUnarchived})
	}
	for _, s := range changes {
		if err := chat.PostSystem(ctx, tx, after.ID, by, at, s); err != nil {
			return err
		}
	}
	return nil
}
