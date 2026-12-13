// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package rules

import (
	"context"
	"errors"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// RulesOfPerson returns the rules a person created or that fire on their
// messages (their sender), for their data export; compliance has checked
// who asks. A rule of a channel the person no longer reads keeps only
// what is about them (redacted): what it matches on and does is the
// channel's.
func (s *Service) RulesOfPerson(ctx context.Context, userID uuid.UUID) ([]Rule, error) {
	list, err := s.store.RulesOfPerson(ctx, userID)
	if err != nil {
		return nil, err
	}
	as := actingAs(ctx, userID)
	for i, r := range list {
		_, err := s.chat.Channel(as, r.ChannelID)
		switch {
		case errors.Is(err, chat.ErrNotFound) || errors.Is(err, chat.ErrForbidden):
			list[i] = r.redacted()
		case err != nil:
			return nil, err
		}
	}
	return list, nil
}

// EraseVisitor deletes the rules a demo visitor created and every rule of
// the channels it created (channels), which its erasure retires; their
// firings go with them, and each channel's members refetch its rules. A
// visit leaves no rule behind, unlike an account's deletion (ErasePerson).
// It may run again.
func (s *Service) EraseVisitor(ctx context.Context, userID uuid.UUID, channels []uuid.UUID) error {
	rules, err := s.store.VisitorRules(ctx, userID, channels)
	if err != nil || len(rules) == 0 {
		return err
	}
	ids := make([]uuid.UUID, len(rules))
	for i, r := range rules {
		ids[i] = r.ID
	}
	return s.store.DeleteRules(ctx, ids, toldOnce(rules))
}

// ErasePerson removes a deleted account from the rules (ADR 0016): a rule
// that fires on their messages goes, since it never fires again; the
// others name no creator; the firings for them as a new member go. It
// may run again.
func (s *Service) ErasePerson(ctx context.Context, userID uuid.UUID) error {
	return s.store.ErasePerson(ctx, userID)
}

// redacted is the rule without its name, words, pattern, instruction and
// delay: what a person who left its channel still learns of it.
func (r Rule) redacted() Rule {
	r.Name, r.Words, r.Pattern, r.Instruction, r.AfterMinutes = "", []string{}, "", "", 0
	return r
}

// toldOnce is one event per channel of rules, the channels in the order
// of their ids: each telling holds the channel's position until the
// commit (ADR 0032), so two transactions must take them in one order, and
// a channel's members refetch its rules once however many went.
func toldOnce(rules []Rule) []assistant.Event {
	slices.SortStableFunc(rules, func(a, b Rule) int { return a.ChannelID.Compare(b.ChannelID) })
	var evs []assistant.Event
	for i, r := range rules {
		if i == 0 || r.ChannelID != rules[i-1].ChannelID {
			evs = append(evs, changed(r))
		}
	}
	return evs
}
