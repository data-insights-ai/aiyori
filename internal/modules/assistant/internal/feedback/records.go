// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package feedback

import (
	"context"
	"time"
	"uuid"
)

// History is what a person's export, the deletion of their account and
// retention need of the feedback; internal/modules/assistant/internal/postgres implements
// it (docs/adr/0016-retention-and-personal-data.md).
type History interface {
	// RatingsByRater lists a person's ratings older than the cursor id,
	// newest first.
	RatingsByRater(ctx context.Context, raterID, before uuid.UUID, limit int) ([]Rating, error)
	// DeleteRatingsOf removes a person's ratings and returns how many.
	DeleteRatingsOf(ctx context.Context, raterID uuid.UUID) (int, error)
	// EvaluationStartsOf lists when a person started the evaluations whose
	// starts are kept, oldest first.
	EvaluationStartsOf(ctx context.Context, userID uuid.UUID) ([]time.Time, error)
	// DeleteEvaluationStartsOf removes a person's starts of evaluations.
	DeleteEvaluationStartsOf(ctx context.Context, userID uuid.UUID) error
	// ExpireEvaluationStarts deletes the starts at or before before and
	// returns how many.
	ExpireEvaluationStarts(ctx context.Context, before time.Time) (int, error)
	// ForgetRatersBefore makes at most limit ratings given before before
	// that still name someone name nobody, and returns how many.
	ForgetRatersBefore(ctx context.Context, before time.Time, limit int) (int, error)
	// VersionsOf, EvaluationSetsOf and EvaluationsOf list everything of
	// the assistants named; an evaluation with its sides and answers.
	VersionsOf(ctx context.Context, assistantIDs []uuid.UUID) ([]SavedVersion, error)
	EvaluationSetsOf(ctx context.Context, assistantIDs []uuid.UUID) ([]EvaluationSet, error)
	EvaluationsOf(ctx context.Context, assistantIDs []uuid.UUID) ([]Evaluation, error)
	// DeleteAssistantFeedback removes the sets and evaluations of the
	// assistants named and every version but their current one.
	DeleteAssistantFeedback(ctx context.Context, assistantIDs []uuid.UUID) error
	// ExpireEvaluations deletes at most limit evaluations finished before
	// before, with their answers, and returns how many.
	ExpireEvaluations(ctx context.Context, before time.Time, limit int) (int, error)
}

// recordPage is how many ratings RatingsBy reads, and the retention
// changes, at once.
const recordPage = 1000

// Records answers for the feedback as personal data. A person's ratings
// are theirs: in their export, gone with their account, and past the
// runs' retention a rating counts on without its rater. So are their
// starts of evaluations, kept for the hourly limit: in their export, gone
// with their account, and deleted once they count no more (LimitWindow).
// The versions,
// sets and evaluations of a person's own assistants are theirs too: in
// their export, and gone with their account except the version the
// assistant runs on; a finished evaluation goes past the runs'
// retention. Its methods check no caller; the asking module does.
type Records struct{ history History }

// NewRecords builds them on the store.
func NewRecords(history History) *Records { return &Records{history: history} }

// AssistantData is what a person's own assistants keep of their writing.
type AssistantData struct {
	Versions    []SavedVersion
	Sets        []EvaluationSet
	Evaluations []Evaluation
}

// RatingsBy returns every rating a person gave, newest first.
func (r *Records) RatingsBy(ctx context.Context, raterID uuid.UUID) ([]Rating, error) {
	var out []Rating
	for before := uuid.Max(); ; {
		page, err := r.history.RatingsByRater(ctx, raterID, before, recordPage)
		if err != nil {
			return nil, err
		}
		out = append(out, page...)
		if len(page) < recordPage {
			return out, nil
		}
		before = page[len(page)-1].ID
	}
}

// Erase removes a deleted account's ratings and starts of evaluations.
func (r *Records) Erase(ctx context.Context, userID uuid.UUID) error {
	if _, err := r.history.DeleteRatingsOf(ctx, userID); err != nil {
		return err
	}
	return r.history.DeleteEvaluationStartsOf(ctx, userID)
}

// StartsBy returns when a person started the evaluations still counted
// for their hourly limit, oldest first.
func (r *Records) StartsBy(ctx context.Context, userID uuid.UUID) ([]time.Time, error) {
	return r.history.EvaluationStartsOf(ctx, userID)
}

// ExpireStarts deletes the starts of evaluations that count for no limit
// at now and returns how many.
func (r *Records) ExpireStarts(ctx context.Context, now time.Time) (int, error) {
	return r.history.ExpireEvaluationStarts(ctx, now.Add(-LimitWindow))
}

// ForgetBefore makes the ratings given before before name nobody, a batch
// at a time, and returns how many.
func (r *Records) ForgetBefore(ctx context.Context, before time.Time) (int, error) {
	return batches(func() (int, error) { return r.history.ForgetRatersBefore(ctx, before, recordPage) })
}

// AssistantsData returns the versions, sets and evaluations of the
// assistants named, a person's own.
func (r *Records) AssistantsData(ctx context.Context, assistantIDs []uuid.UUID) (AssistantData, error) {
	var out AssistantData
	if len(assistantIDs) == 0 {
		return out, nil
	}
	var err error
	if out.Versions, err = r.history.VersionsOf(ctx, assistantIDs); err != nil {
		return out, err
	}
	if out.Sets, err = r.history.EvaluationSetsOf(ctx, assistantIDs); err != nil {
		return out, err
	}
	out.Evaluations, err = r.history.EvaluationsOf(ctx, assistantIDs)
	return out, err
}

// EraseAssistants removes what the assistants named keep of their
// erased owner's writing before they become the organization's.
func (r *Records) EraseAssistants(ctx context.Context, assistantIDs []uuid.UUID) error {
	if len(assistantIDs) == 0 {
		return nil
	}
	return r.history.DeleteAssistantFeedback(ctx, assistantIDs)
}

// ExpireBefore deletes the evaluations finished before before, a batch at
// a time, and returns how many.
func (r *Records) ExpireBefore(ctx context.Context, before time.Time) (int, error) {
	return batches(func() (int, error) { return r.history.ExpireEvaluations(ctx, before, recordPage) })
}

// batches runs one until it changes less than a full batch.
func batches(one func() (int, error)) (int, error) {
	total := 0
	for {
		n, err := one()
		total += n
		if err != nil || n < recordPage {
			return total, err
		}
	}
}
