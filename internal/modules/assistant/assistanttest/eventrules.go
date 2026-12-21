// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/rules"
)

// EventRules is an in-memory rules.Store; Events holds the changes
// it would have written to the outbox.
type EventRules struct {
	mu      sync.Mutex
	rules   map[uuid.UUID]rules.Rule
	firings map[[2]uuid.UUID]time.Time
	runs    map[uuid.UUID][]time.Time
	Events  []assistant.Event
}

// NewEventRules returns an empty store.
func NewEventRules() *EventRules {
	return &EventRules{rules: map[uuid.UUID]rules.Rule{}, firings: map[[2]uuid.UUID]time.Time{}, runs: map[uuid.UUID][]time.Time{}}
}

func (s *EventRules) lock() func() {
	s.mu.Lock()
	return s.mu.Unlock
}

func (s *EventRules) matching(keep func(rules.Rule) bool) []rules.Rule {
	var out []rules.Rule
	for _, r := range s.rules {
		if keep(r) {
			out = append(out, r)
		}
	}
	// Oldest first, as the store lists them.
	slices.SortFunc(out, func(a, b rules.Rule) int { return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), a.ID.Compare(b.ID)) })
	return out
}

// RulesOf implements rules.Store.
func (s *EventRules) RulesOf(_ context.Context, channelID uuid.UUID) ([]rules.Rule, error) {
	defer s.lock()()
	return s.matching(func(r rules.Rule) bool { return r.ChannelID == channelID }), nil
}

// Rule implements rules.Store.
func (s *EventRules) Rule(_ context.Context, id uuid.UUID) (rules.Rule, error) {
	defer s.lock()()
	r, ok := s.rules[id]
	if !ok {
		return rules.Rule{}, assistant.ErrNotFound
	}
	return r, nil
}

// InsertRule implements rules.Store.
func (s *EventRules) InsertRule(_ context.Context, r rules.Rule, limit int, ev assistant.Event) error {
	defer s.lock()()
	if len(s.matching(func(o rules.Rule) bool { return o.ChannelID == r.ChannelID })) >= limit {
		return fmt.Errorf("%w: a channel holds at most %d event rules", assistant.ErrConflict, limit)
	}
	if s.taken(r) {
		return fmt.Errorf("%w: name", assistant.ErrConflict)
	}
	s.rules[r.ID] = r
	s.Events = append(s.Events, ev)
	return nil
}

func (s *EventRules) taken(r rules.Rule) bool {
	return slices.ContainsFunc(slices.Collect(maps.Values(s.rules)), func(o rules.Rule) bool {
		return o.ID != r.ID && o.ChannelID == r.ChannelID && o.Name == r.Name
	})
}

// UpdateRule implements rules.Store.
func (s *EventRules) UpdateRule(_ context.Context, r rules.Rule, readAt time.Time, ev assistant.Event) error {
	defer s.lock()()
	old, ok := s.rules[r.ID]
	if old.Copied {
		return rules.ErrCopied
	}
	if !ok || !old.UpdatedAt.Equal(readAt) || s.taken(r) {
		return fmt.Errorf("%w: version", assistant.ErrConflict)
	}
	old.Name, old.Words, old.Pattern, old.Instruction = r.Name, r.Words, r.Pattern, r.Instruction
	old.AfterMinutes, old.Paused, old.UpdatedAt = r.AfterMinutes, r.Paused, r.UpdatedAt
	s.rules[r.ID] = old
	s.Events = append(s.Events, ev)
	return nil
}

// DeleteRule implements rules.Store.
func (s *EventRules) DeleteRule(_ context.Context, id uuid.UUID, ev assistant.Event) error {
	defer s.lock()()
	if _, ok := s.rules[id]; !ok {
		return assistant.ErrNotFound
	}
	if s.rules[id].Copied {
		return rules.ErrCopied
	}
	delete(s.rules, id)
	for k := range s.firings {
		if k[0] == id {
			delete(s.firings, k)
		}
	}
	s.Events = append(s.Events, ev)
	return nil
}

// ActiveRules implements rules.Store.
func (s *EventRules) ActiveRules(_ context.Context, channelID uuid.UUID, kinds []rules.Kind) ([]rules.Rule, error) {
	defer s.lock()()
	return s.matching(func(r rules.Rule) bool {
		return r.ChannelID == channelID && !r.Paused && slices.Contains(kinds, r.Kind)
	}), nil
}

// FollowUpRules implements rules.Store.
func (s *EventRules) FollowUpRules(_ context.Context, after uuid.UUID, limit int) ([]rules.Rule, error) {
	defer s.lock()()
	out := s.matching(func(r rules.Rule) bool {
		return (r.Kind == rules.KindQuestion || r.Kind == rules.KindActionItem) && !r.Paused && r.ID.Compare(after) > 0
	})
	// By id, the cursor's order.
	slices.SortFunc(out, func(a, b rules.Rule) int { return a.ID.Compare(b.ID) })
	return out[:min(limit, len(out))], nil
}

// Fire implements rules.Store.
func (s *EventRules) Fire(_ context.Context, ruleID, subjectID uuid.UUID, at time.Time) (bool, error) {
	defer s.lock()()
	key := [2]uuid.UUID{ruleID, subjectID}
	if _, ok := s.firings[key]; ok {
		return false, nil
	}
	s.firings[key] = at
	return true, nil
}

// Unfire implements rules.Store.
func (s *EventRules) Unfire(_ context.Context, ruleID, subjectID uuid.UUID) error {
	defer s.lock()()
	delete(s.firings, [2]uuid.UUID{ruleID, subjectID})
	return nil
}

// RulesOfPerson implements rules.Store.
func (s *EventRules) RulesOfPerson(_ context.Context, userID uuid.UUID) ([]rules.Rule, error) {
	defer s.lock()()
	return s.matching(func(r rules.Rule) bool { return r.CreatedBy == userID || r.SenderID == userID }), nil
}

// ErasePerson implements rules.Store.
func (s *EventRules) ErasePerson(_ context.Context, userID uuid.UUID) error {
	defer s.lock()()
	for id, r := range s.rules {
		switch {
		case r.SenderID == userID:
			delete(s.rules, id)
		case r.CreatedBy == userID:
			r.CreatedBy = uuid.UUID{}
			s.rules[id] = r
		}
	}
	for k := range s.firings {
		if k[1] == userID {
			delete(s.firings, k)
		}
	}
	return nil
}

// TakeRun implements rules.Store.
func (s *EventRules) TakeRun(_ context.Context, channelID uuid.UUID, at, since time.Time, limit int) (bool, error) {
	defer s.lock()()
	n := 0
	for _, t := range s.runs[channelID] {
		if t.After(since) {
			n++
		}
	}
	if n >= limit {
		return false, nil
	}
	s.runs[channelID] = append(s.runs[channelID], at)
	return true, nil
}

// PruneRuns implements rules.Store.
func (s *EventRules) PruneRuns(_ context.Context, before time.Time) error {
	defer s.lock()()
	for id, times := range s.runs {
		s.runs[id] = slices.DeleteFunc(times, func(t time.Time) bool { return !t.After(before) })
	}
	return nil
}

// VisitorRules implements rules.Store.
func (s *EventRules) VisitorRules(_ context.Context, userID uuid.UUID, channels []uuid.UUID) ([]rules.Rule, error) {
	defer s.lock()()
	return s.matching(func(r rules.Rule) bool {
		return r.CreatedBy == userID || slices.Contains(channels, r.ChannelID)
	}), nil
}

// DeleteRules implements rules.Store.
func (s *EventRules) DeleteRules(_ context.Context, ids []uuid.UUID, evs []assistant.Event) error {
	defer s.lock()()
	for _, id := range ids {
		delete(s.rules, id)
		for k := range s.firings {
			if k[0] == id {
				delete(s.firings, k)
			}
		}
	}
	s.Events = append(s.Events, evs...)
	return nil
}
