// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// quiet is a quiet trigger's count in a place, and the newest message
// when it last fired.
type quiet struct {
	workflows.Quiet
	fired uuid.UUID
}

// HeardQuiet implements workflows.ActivityStore.
func (s *Store) HeardQuiet(_ context.Context, q workflows.Quiet, since time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	q.MessageIDs, q.FirstAt = []uuid.UUID{q.LastID}, q.LastAt
	i := slices.IndexFunc(s.quiets, func(o quiet) bool { return o.WorkflowID == q.WorkflowID && o.ChannelID == q.ChannelID })
	if i < 0 {
		s.quiets = append(s.quiets, quiet{Quiet: q})
		return nil
	}
	had := s.quiets[i]
	if q.LastID.Compare(had.fired) <= 0 || slices.Contains(had.MessageIDs, q.LastID) {
		return nil
	}
	if had.Version == q.Version && !had.FirstAt.Before(since) && len(had.MessageIDs) > 0 {
		q = counted(had, q)
	}
	s.quiets[i] = quiet{Quiet: q, fired: had.fired}
	return nil
}

// counted is had with the message of q counted too.
func counted(had quiet, q workflows.Quiet) workflows.Quiet {
	q.MessageIDs = slices.Clone(had.MessageIDs)
	if len(had.MessageIDs) < had.MinMessages {
		q.MessageIDs = append(q.MessageIDs, q.LastID)
	}
	if had.FirstAt.Before(q.FirstAt) {
		q.FirstAt = had.FirstAt
	}
	if had.LastAt.After(q.LastAt) {
		q.LastAt = had.LastAt
	}
	if had.LastID.Compare(q.LastID) > 0 {
		q.LastID = had.LastID
	}
	return q
}

// DueQuiet implements workflows.ActivityStore. Like DueSchedule it lets
// its lock go while fire runs.
func (s *Store) DueQuiet(_ context.Context, now time.Time, skip []uuid.UUID, fire workflows.FireQuiet) (uuid.UUID, []workflows.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.quiets, func(q quiet) bool { return q.Due(now) && !slices.Contains(skip, q.WorkflowID) })
	if i < 0 {
		return uuid.UUID{}, nil, nil
	}
	due := s.quiets[i].Quiet
	at := s.index(due.WorkflowID)
	if at < 0 || !s.workflows[at].Acts() || s.workflows[at].Version != due.Version {
		s.firedQuiet(i)
		return due.WorkflowID, nil, nil
	}
	w := clone(s.workflows[at])
	s.mu.Unlock()
	starts, err := fire(w, due)
	s.mu.Lock()
	if err != nil {
		return due.WorkflowID, nil, err
	}
	s.firedQuiet(i)
	var started []workflows.Run
	for _, st := range starts {
		r, added, err := s.insertRun(st.Run, st.Limits)
		if err != nil {
			return due.WorkflowID, started, err
		}
		if added {
			started = append(started, r)
		}
	}
	return due.WorkflowID, started, nil
}

// firedQuiet starts the count at i anew; the caller holds the lock.
func (s *Store) firedQuiet(i int) {
	s.quiets[i].fired, s.quiets[i].MessageIDs = s.quiets[i].LastID, nil
}

// OpenForm implements workflows.ActivityStore.
func (s *Store) OpenForm(_ context.Context, f workflows.Form) (workflows.Form, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, had := range s.forms {
		if had.WorkflowID == f.WorkflowID && had.ChannelID == f.ChannelID {
			return had, nil
		}
	}
	f.PosterID = uuid.UUID{}
	s.forms = append(s.forms, f)
	return f, nil
}

// FormPosted implements workflows.ActivityStore.
func (s *Store) FormPosted(_ context.Context, messageID, posterID uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.forms {
		if s.forms[i].MessageID == messageID {
			s.forms[i].PosterID = posterID
		}
	}
	return nil
}

// Forms implements workflows.ActivityStore.
func (s *Store) Forms(_ context.Context, after uuid.UUID, limit int) ([]workflows.Form, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.DeleteFunc(slices.Clone(s.forms), func(f workflows.Form) bool { return f.MessageID.Compare(after) <= 0 })
	slices.SortFunc(out, func(a, b workflows.Form) int { return a.MessageID.Compare(b.MessageID) })
	return out[:min(limit, len(out))], nil
}

// FormOf implements workflows.ActivityStore.
func (s *Store) FormOf(_ context.Context, messageID uuid.UUID) (workflows.Form, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.forms {
		if f.MessageID == messageID {
			return f, nil
		}
	}
	return workflows.Form{}, workflows.ErrNotFound
}

// DeleteForm implements workflows.ActivityStore.
func (s *Store) DeleteForm(_ context.Context, messageID uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forms = slices.DeleteFunc(s.forms, func(f workflows.Form) bool { return f.MessageID == messageID })
	return nil
}
