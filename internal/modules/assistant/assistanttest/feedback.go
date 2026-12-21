// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Feedback is an in-memory feedback.Store and feedback.History on
// the runs and saved versions of the fakes beside it.
type Feedback struct {
	mu          sync.Mutex
	runs        *Runs
	store       *Store
	ratings     []feedback.Rating
	sets        map[uuid.UUID]feedback.EvaluationSet
	evaluations map[uuid.UUID]feedback.Evaluation
	// answerRuns are the runs of the evaluations' answers, by evaluation.
	answerRuns map[uuid.UUID][]uuid.UUID
	// starts are who started an evaluation when; deleting one keeps them.
	starts []evaluationStart
	events []assistant.Event
}

// NewFeedback returns an empty store on runs and store.
func NewFeedback(runs *Runs, store *Store) *Feedback {
	return &Feedback{
		runs: runs, store: store, sets: map[uuid.UUID]feedback.EvaluationSet{}, evaluations: map[uuid.UUID]feedback.Evaluation{},
		answerRuns: map[uuid.UUID][]uuid.UUID{},
	}
}

func (f *Feedback) lock() func() { f.mu.Lock(); return f.mu.Unlock }

func (f *Feedback) told(evs ...assistant.Event) {
	for _, ev := range evs {
		if len(ev.Topics) > 0 {
			f.events = append(f.events, ev)
		}
	}
}

// Events returns the changes written, oldest first.
func (f *Feedback) Events() []assistant.Event {
	defer f.lock()()
	return slices.Clone(f.events)
}

// RatedRun implements feedback.Store.
func (f *Feedback) RatedRun(_ context.Context, id uuid.UUID) (feedback.RatedRun, error) {
	r, ok := f.runs.Recorded(id)
	if !ok {
		return feedback.RatedRun{}, assistant.ErrNotFound
	}
	return feedback.RatedRun{
		ID: r.ID, AssistantID: r.AssistantID, ChannelID: r.ChannelID, RequestedBy: r.RequestedBy, Version: r.AssistantVersion,
		Trigger: r.Trigger, State: r.State,
	}, nil
}

// SaveRating implements feedback.Store.
func (f *Feedback) SaveRating(_ context.Context, r feedback.Rating, evs []assistant.Event) error {
	defer f.lock()()
	if i := f.rating(r.AnswerID, r.RaterID); i >= 0 {
		r.ID = f.ratings[i].ID
		f.ratings[i] = r
	} else {
		f.ratings = append(f.ratings, r)
	}
	f.told(evs...)
	return nil
}

func (f *Feedback) rating(answerID, raterID uuid.UUID) int {
	return slices.IndexFunc(f.ratings, func(r feedback.Rating) bool { return r.AnswerID == answerID && r.RaterID == raterID })
}

// DeleteRating implements feedback.Store.
func (f *Feedback) DeleteRating(_ context.Context, answerID, raterID uuid.UUID, evs []assistant.Event) error {
	defer f.lock()()
	i := f.rating(answerID, raterID)
	if i < 0 {
		return assistant.ErrNotFound
	}
	f.ratings = slices.Delete(f.ratings, i, i+1)
	f.told(evs...)
	return nil
}

// RatingsOf implements feedback.Store.
func (f *Feedback) RatingsOf(_ context.Context, raterID uuid.UUID, answerIDs []uuid.UUID) ([]feedback.Rating, error) {
	return f.page(func(r feedback.Rating) bool {
		return r.RaterID == raterID && slices.Contains(answerIDs, r.AnswerID)
	}, uuid.Max(), len(answerIDs)), nil
}

// RatingsByRater implements feedback.RatingHistory.
func (f *Feedback) RatingsByRater(_ context.Context, raterID, before uuid.UUID, limit int) ([]feedback.Rating, error) {
	return f.page(func(r feedback.Rating) bool { return r.RaterID == raterID }, before, limit), nil
}

func (f *Feedback) page(keep func(feedback.Rating) bool, before uuid.UUID, limit int) []feedback.Rating {
	defer f.lock()()
	var out []feedback.Rating
	for _, r := range f.ratings {
		if keep(r) && r.ID.Compare(before) < 0 {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b feedback.Rating) int { return b.ID.Compare(a.ID) })
	return out[:min(len(out), limit)]
}

// DeleteRatingsOf implements feedback.RatingHistory.
func (f *Feedback) DeleteRatingsOf(_ context.Context, raterID uuid.UUID) (int, error) {
	defer f.lock()()
	n := len(f.ratings)
	f.ratings = slices.DeleteFunc(f.ratings, func(r feedback.Rating) bool { return r.RaterID == raterID })
	return n - len(f.ratings), nil
}

type evaluationStart struct {
	by uuid.UUID
	at time.Time
}

// EvaluationStartsOf implements feedback.History.
func (f *Feedback) EvaluationStartsOf(_ context.Context, userID uuid.UUID) ([]time.Time, error) {
	defer f.lock()()
	var out []time.Time
	for _, s := range f.starts {
		if s.by == userID {
			out = append(out, s.at)
		}
	}
	return out, nil
}

// DeleteEvaluationStartsOf implements feedback.History.
func (f *Feedback) DeleteEvaluationStartsOf(_ context.Context, userID uuid.UUID) error {
	defer f.lock()()
	f.starts = slices.DeleteFunc(f.starts, func(s evaluationStart) bool { return s.by == userID })
	return nil
}

// ExpireEvaluationStarts implements feedback.History.
func (f *Feedback) ExpireEvaluationStarts(_ context.Context, before time.Time) (int, error) {
	defer f.lock()()
	n := len(f.starts)
	f.starts = slices.DeleteFunc(f.starts, func(s evaluationStart) bool { return !s.at.After(before) })
	return n - len(f.starts), nil
}

// ForgetRatersBefore implements feedback.RatingHistory.
func (f *Feedback) ForgetRatersBefore(_ context.Context, before time.Time, limit int) (int, error) {
	defer f.lock()()
	n := 0
	for i, r := range f.ratings {
		if n < limit && r.RaterID != (uuid.UUID{}) && r.RatedAt.Before(before) {
			f.ratings[i].RaterID = uuid.UUID{}
			n++
		}
	}
	return n, nil
}

// Ratings returns every rating stored.
func (f *Feedback) Ratings() []feedback.Rating {
	defer f.lock()()
	return slices.Clone(f.ratings)
}

// VersionResults implements feedback.Store, from the runs and ratings.
func (f *Feedback) VersionResults(_ context.Context, assistantID uuid.UUID, before, limit int) ([]feedback.VersionResult, error) {
	var out []feedback.VersionResult
	for _, v := range f.store.Versions(assistantID) {
		if v >= before || len(out) == limit {
			continue
		}
		out = append(out, f.result(assistantID, v, f.store.Saved(assistantID, v)))
	}
	return out, nil
}

func (f *Feedback) result(assistantID uuid.UUID, v int, saved assistant.Settings) feedback.VersionResult {
	res := feedback.VersionResult{
		Version: v, Provider: saved.Provider, Model: saved.Model, Instructions: saved.Instructions,
		Browser: saved.Browser, Workspace: saved.Workspace, Web: saved.Web, CreatedAt: saved.UpdatedAt, Reasons: map[feedback.Reason]int{},
	}
	for _, r := range f.runs.All() {
		if r.AssistantID != assistantID || r.AssistantVersion != v || r.Trigger == runs.TriggerEvaluation || r.Trigger == runs.TriggerObserve {
			continue
		}
		res.Answers++
		res.CostUSD += r.Usage.CostUSD
		if r.State == chat.AnswerFailed {
			res.Failed++
		}
	}
	defer f.lock()()
	for _, rating := range f.ratings {
		if rating.AssistantID != assistantID || rating.Version != v {
			continue
		}
		if rating.Helpful {
			res.Helpful++
			continue
		}
		res.Unhelpful++
		if rating.Reason != "" {
			res.Reasons[rating.Reason]++
		}
	}
	return res
}

// Version implements feedback.Store.
func (f *Feedback) Version(ctx context.Context, assistantID uuid.UUID, v int) (feedback.Version, error) {
	return f.store.Version(ctx, assistantID, v)
}

// EvaluationSets implements feedback.Store.
func (f *Feedback) EvaluationSets(_ context.Context, assistantID uuid.UUID) ([]feedback.EvaluationSet, error) {
	defer f.lock()()
	var out []feedback.EvaluationSet
	for _, s := range f.sets {
		if s.AssistantID == assistantID {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b feedback.EvaluationSet) int { return cmp.Or(cmp.Compare(a.Name, b.Name), a.ID.Compare(b.ID)) })
	return out, nil
}

// EvaluationSet implements feedback.Store.
func (f *Feedback) EvaluationSet(_ context.Context, id uuid.UUID) (feedback.EvaluationSet, error) {
	defer f.lock()()
	s, ok := f.sets[id]
	if !ok {
		return feedback.EvaluationSet{}, assistant.ErrNotFound
	}
	return s, nil
}

// CountEvaluationSets implements feedback.Store.
func (f *Feedback) CountEvaluationSets(ctx context.Context, assistantID uuid.UUID) (int, error) {
	sets, err := f.EvaluationSets(ctx, assistantID)
	return len(sets), err
}

// InsertEvaluationSet implements feedback.Store.
func (f *Feedback) InsertEvaluationSet(_ context.Context, s feedback.EvaluationSet, ev assistant.Event) error {
	defer f.lock()()
	f.sets[s.ID] = s
	f.told(ev)
	return nil
}

// UpdateAgentEvaluationSet implements feedback.Store.
func (f *Feedback) UpdateAgentEvaluationSet(_ context.Context, s feedback.EvaluationSet, ev assistant.Event) error {
	defer f.lock()()
	if _, ok := f.sets[s.ID]; !ok {
		return assistant.ErrNotFound
	}
	f.sets[s.ID] = s
	f.told(ev)
	return nil
}

// DeleteAgentEvaluationSet implements feedback.Store: its evaluations keep
// their questions and lose the set.
func (f *Feedback) DeleteAgentEvaluationSet(_ context.Context, id uuid.UUID, ev assistant.Event) error {
	defer f.lock()()
	if _, ok := f.sets[id]; !ok {
		return assistant.ErrNotFound
	}
	delete(f.sets, id)
	for k, e := range f.evaluations {
		if e.SetID == id {
			e.SetID = uuid.UUID{}
			f.evaluations[k] = e
		}
	}
	f.told(ev)
	return nil
}
