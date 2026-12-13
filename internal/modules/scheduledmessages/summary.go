// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
)

// Summary is what the sidebar shows of what a person set aside for later
// without listing it: their drafts and the channels with one, their
// scheduled messages and the failed ones among them, their due reminders.
type Summary struct {
	Drafts        int
	Scheduled     int
	Failed        int
	DueReminders  int
	DraftChannels []uuid.UUID
}

// Drafts is what the summary asks of the drafts module.
type Drafts interface {
	SummaryOf(ctx context.Context) (drafts.Summary, error)
}

// Reminders is what the summary asks of the reminders module.
type Reminders interface {
	DueCount(ctx context.Context) (int, error)
}

// Summary counts what the caller set aside for later; a key limited to
// channels counts only what is in them. The drafts and reminders modules
// answer for theirs (Module.Needs), each as the caller.
func (s *Service) Summary(ctx context.Context, d Drafts, r Reminders) (Summary, error) {
	p, err := Caller(ctx)
	if err != nil {
		return Summary{}, err
	}
	out := Summary{}
	if out.Scheduled, out.Failed, err = s.store.CountOf(ctx, p.UserID, p.Channels); err != nil {
		return Summary{}, err
	}
	drafted, err := d.SummaryOf(ctx)
	if err != nil {
		return Summary{}, err
	}
	out.Drafts, out.DraftChannels = drafted.Drafts, drafted.Channels
	if out.DueReminders, err = r.DueCount(ctx); err != nil {
		return Summary{}, err
	}
	return out, nil
}
