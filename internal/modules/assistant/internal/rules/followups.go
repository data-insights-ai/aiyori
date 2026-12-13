// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package rules

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
)

const (
	// rulesPage is how many follow-up rules one read of a round takes.
	rulesPage = 100
	// entriesPerRule is how many items one rule reminds of in a round; the
	// next round takes the rest.
	entriesPerRule = 50
	// lookBack is how far back past its time a round still finds an item:
	// a round runs every minute, so only an api down that long misses one.
	lookBack = 7 * 24 * time.Hour
	// remindIn puts a reminder just after now, which reminders requires;
	// the reminders' next round delivers it.
	remindIn = time.Minute
)

// FollowUps reminds, for each follow-up rule not paused, the person
// concerned of each open item of its channel's record past the rule's
// time, once: whom an open question is asked, AfterMinutes after it was
// confirmed, and the owner of an action item, AfterMinutes past its due
// date. The reminder is that person's alone, about the item's message
// where they may still read it, and names the rule's assistant as who
// set it (reminders.RemindFor); no model is called and nobody else hears
// of it. It is no request of a person: the api runs it every
// ASSISTANT_TASKS_INTERVAL. A reminder that fails for good (the person may no
// longer read the message, their reminders are full) is not tried again;
// one that fails otherwise is, in the next round.
func (s *Service) FollowUps(ctx context.Context) error {
	if err := s.store.PruneRuns(ctx, s.now().Add(-time.Hour)); err != nil {
		return err
	}
	var after uuid.UUID
	for {
		rules, err := s.store.FollowUpRules(ctx, after, rulesPage)
		if err != nil {
			return err
		}
		enabled, err := s.enabledOf(ctx, rules)
		if err != nil {
			return err
		}
		for _, r := range rules {
			if !slices.Contains(enabled, r.AssistantID) {
				continue
			}
			if err := s.followUp(ctx, r); err != nil {
				return err
			}
		}
		if len(rules) < rulesPage {
			return nil
		}
		after = rules[len(rules)-1].ID
	}
}

func (s *Service) enabledOf(ctx context.Context, rules []Rule) ([]uuid.UUID, error) {
	if len(rules) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, len(rules))
	for i, r := range rules {
		ids[i] = r.AssistantID
	}
	return s.accounts.ActiveOf(ctx, ids)
}

// followUp reminds of the items of r's channel due now.
func (s *Service) followUp(ctx context.Context, r Rule) error {
	if _, ok := s.place(ctx, r); !ok {
		return nil
	}
	now := s.now()
	to := now.Add(-time.Duration(r.AfterMinutes) * time.Minute)
	kind := memory.KindQuestion
	if r.Kind == KindActionItem {
		kind = memory.KindActionItem
	}
	due, err := s.entries.FollowUpsDue(ctx, r.ChannelID, kind, to.Add(-lookBack), to, entriesPerRule)
	if err != nil {
		return err
	}
	for _, e := range due {
		if err := s.remind(ctx, r, e, now); err != nil {
			return err
		}
	}
	return nil
}

// remind reminds e's owner for r once, and only while they read the
// channel: the reminder carries the item's text, which reaches nobody the
// channel no longer lets read it, even when its message is gone.
func (s *Service) remind(ctx context.Context, r Rule, e memory.Entry, now time.Time) error {
	first, err := s.store.Fire(ctx, r.ID, e.ID, now)
	if err != nil || !first {
		return err
	}
	_, err = s.chat.Channel(actingAs(ctx, e.OwnerID), r.ChannelID)
	switch {
	case errors.Is(err, chat.ErrNotFound) || errors.Is(err, chat.ErrForbidden):
		return nil
	case err != nil:
		return errors.Join(err, s.store.Unfire(ctx, r.ID, e.ID))
	}
	at := now.Add(remindIn)
	in := reminders.NewReminder{MessageID: e.MessageID, Text: e.Text, RemindAt: at}
	_, err = s.reminders.RemindFor(actingAs(ctx, r.AssistantID), e.OwnerID, uuid.UUID{}, in)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, reminders.ErrForbidden), errors.Is(err, reminders.ErrInvalidInput), errors.Is(err, reminders.ErrNotFound),
		errors.Is(err, reminders.ErrConflict):
		s.logger.LogAttrs(ctx, slog.LevelInfo, "event rules: a follow-up could not remind its person",
			slog.String("rule", r.ID.String()), slog.String("entry", e.ID.String()), slog.Any("error", err))
		return nil
	default:
		return errors.Join(err, s.store.Unfire(ctx, r.ID, e.ID))
	}
}
