// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"cmp"
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// askRow is one person an ask waits for.
type askRow struct {
	workflows.Asked
	person uuid.UUID
}

// SetAsked implements workflows.AskStore; Told records whom it told.
func (s *Store) SetAsked(_ context.Context, a workflows.Asked, people []uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var kept []askRow
	for _, row := range s.asks {
		switch {
		case row.MessageID != a.MessageID:
			kept = append(kept, row)
		case slices.Contains(people, row.person):
			kept = append(kept, row)
			people = slices.DeleteFunc(slices.Clone(people), func(id uuid.UUID) bool { return id == row.person })
		default:
			s.Told = append(s.Told, row.person)
		}
	}
	for _, person := range people {
		kept = append(kept, askRow{Asked: a, person: person})
		s.Told = append(s.Told, person)
	}
	s.asksMu.Lock()
	defer s.asksMu.Unlock()
	s.asks = kept
	return nil
}

// NoteQuestion implements workflows.AskStore.
func (s *Store) NoteQuestion(ctx context.Context, a workflows.Asked, people, before []uuid.UUID) (uuid.UUID, error) {
	noted, err := s.Questions(ctx, a.RunID, a.EffectID)
	if err != nil {
		return uuid.UUID{}, err
	}
	for _, id := range noted {
		if a.SameQuestion(id) && !slices.Contains(before, id) {
			return id, nil
		}
	}
	return a.MessageID, s.SetAsked(ctx, a, people)
}

// Questions implements workflows.AskStore; it takes only its own lock,
// since a step is closed under the store's (SettleAbandoned).
func (s *Store) Questions(_ context.Context, runID, effectID uuid.UUID) ([]uuid.UUID, error) {
	s.asksMu.Lock()
	defer s.asksMu.Unlock()
	var out []uuid.UUID
	for _, row := range s.asks {
		if row.RunID == runID && row.EffectID == effectID && !slices.Contains(out, row.MessageID) {
			out = append(out, row.MessageID)
		}
	}
	return out, nil
}

// AskedOf implements workflows.AskStore.
func (s *Store) AskedOf(
	_ context.Context, person, channelID uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int,
) ([]workflows.Asked, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Asked
	for _, row := range s.asks {
		behind := row.CreatedAt.After(afterAt) || row.CreatedAt.Equal(afterAt) && row.MessageID.Compare(afterID) > 0
		if row.person == person && behind && (channelID == (uuid.UUID{}) || row.ChannelID == channelID) && s.waits(row.Asked) {
			out = append(out, row.Asked)
		}
	}
	slices.SortFunc(out, func(a, b workflows.Asked) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return a.MessageID.Compare(b.MessageID)
	})
	return out[:min(limit, len(out))], nil
}

// AskedOne implements workflows.AskStore.
func (s *Store) AskedOne(_ context.Context, person, messageID uuid.UUID) (workflows.Asked, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, row := range s.asks {
		if row.person == person && row.MessageID == messageID && s.waits(row.Asked) {
			return row.Asked, nil
		}
	}
	return workflows.Asked{}, workflows.ErrNotFound
}

// waits reports whether a's step is still its open run's current one.
func (s *Store) waits(a workflows.Asked) bool {
	for _, r := range s.runs {
		if r.ID == a.RunID {
			return r.EndedAt.IsZero() && s.current(r, cmp.Or(a.EffectID, a.MessageID))
		}
	}
	return false
}

// keepUnconfirmed keeps the versions whose calls now wait, telling each
// person the first time; the caller holds the lock.
func (s *Store) keepUnconfirmed(list []workflows.Unconfirmed) {
	for _, u := range list {
		if !slices.ContainsFunc(s.unconfirmed, func(o workflows.Unconfirmed) bool {
			return o.WorkflowID == u.WorkflowID && o.Version == u.Version && o.PersonID == u.PersonID
		}) {
			s.unconfirmed = append(s.unconfirmed, u)
			s.Told = append(s.Told, u.PersonID)
		}
	}
}

// dropUnconfirmed takes the waits drop names, telling each person when
// tell; the caller holds the lock.
func (s *Store) dropUnconfirmed(drop func(confirmation) bool, tell bool) {
	s.unconfirmed = slices.DeleteFunc(s.unconfirmed, func(u workflows.Unconfirmed) bool {
		gone := drop(confirmation{workflowID: u.WorkflowID, version: u.Version, by: u.PersonID})
		if gone && tell {
			s.Told = append(s.Told, u.PersonID)
		}
		return gone
	})
}

// UnconfirmedOf implements workflows.AskStore.
func (s *Store) UnconfirmedOf(
	_ context.Context, person, channelID uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int,
) ([]workflows.Unconfirmed, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Unconfirmed
	for _, u := range s.unconfirmed {
		behind := u.CreatedAt.After(afterAt) || u.CreatedAt.Equal(afterAt) && u.ID.Compare(afterID) > 0
		if u.PersonID == person && behind && (channelID == (uuid.UUID{}) || u.ChannelID == channelID) && s.openOf(u) {
			out = append(out, u)
		}
	}
	slices.SortFunc(out, func(a, b workflows.Unconfirmed) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return a.ID.Compare(b.ID)
	})
	return out[:min(limit, len(out))], nil
}

// UnconfirmedOne implements workflows.AskStore.
func (s *Store) UnconfirmedOne(_ context.Context, person, id uuid.UUID) (workflows.Unconfirmed, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.unconfirmed {
		if u.PersonID == person && u.ID == id && s.openOf(u) {
			return u, nil
		}
	}
	return workflows.Unconfirmed{}, workflows.ErrNotFound
}

// openOf reports whether u's version is the current one and a run of it
// open.
func (s *Store) openOf(u workflows.Unconfirmed) bool {
	if i := s.index(u.WorkflowID); i < 0 || s.workflows[i].Version != u.Version {
		return false
	}
	return slices.ContainsFunc(s.runs, func(r workflows.Run) bool {
		return r.WorkflowID == u.WorkflowID && r.Version == u.Version && r.EndedAt.IsZero()
	})
}

// Reviewing implements workflows.AskStore.
func (s *Store) Reviewing(_ context.Context, person, channelID uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]workflows.Review, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	behind := func(w workflows.Workflow) bool {
		return w.CreatedAt.After(afterAt) || w.CreatedAt.Equal(afterAt) && w.ID.Compare(afterID) > 0
	}
	var out []workflows.Review
	for _, w := range s.workflows {
		if reviewing(w, person) && behind(w) && channelID == (uuid.UUID{}) {
			out = append(out, workflows.Review{WorkflowID: w.ID, Name: w.Name, CreatedAt: w.CreatedAt})
		}
	}
	for _, d := range s.drafts {
		if d.OwnerID == person && behind(d) && (channelID == (uuid.UUID{}) || channelID == d.ChannelID) {
			out = append(out, reviewOfDraft(d))
		}
	}
	slices.SortFunc(out, func(a, b workflows.Review) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return a.WorkflowID.Compare(b.WorkflowID)
	})
	return out[:min(limit, len(out))], nil
}

// ReviewingOne implements workflows.AskStore.
func (s *Store) ReviewingOne(_ context.Context, person, id uuid.UUID) (workflows.Review, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.index(id); i >= 0 && reviewing(s.workflows[i], person) {
		w := s.workflows[i]
		return workflows.Review{WorkflowID: w.ID, Name: w.Name, CreatedAt: w.CreatedAt}, nil
	}
	if i := s.draft(person, id); i >= 0 {
		return reviewOfDraft(s.drafts[i]), nil
	}
	return workflows.Review{}, workflows.ErrNotFound
}

// reviewing reports whether w is person's own, waiting for them to check it.
func reviewing(w workflows.Workflow, person uuid.UUID) bool {
	return w.Personal() && w.OwnerID == person && !w.Enabled && w.PausedReason == workflows.ErrorReview
}
