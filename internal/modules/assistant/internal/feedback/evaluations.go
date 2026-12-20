// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package feedback

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// The bounds of an evaluation set.
const (
	maxSets      = 50
	maxName      = 100
	maxQuestions = 20
	maxQuestion  = 4000
	// maxInstructions is the assistant module's bound on instructions.
	maxInstructions = 20000
)

// LimitWindow is the span over which a person's starts of evaluations
// count against AI_EVALUATIONS_PER_PERSON_PER_HOUR; an older start counts
// no more and the retention sweep deletes it.
const LimitWindow = time.Hour

// EvaluationSets lists an assistant's sets by name to whoever manages it.
func (s *Service) EvaluationSets(ctx context.Context, assistantID uuid.UUID) ([]EvaluationSet, error) {
	if _, err := s.assistants.Managed(ctx, assistantID); err != nil {
		return nil, err
	}
	return s.store.EvaluationSets(ctx, assistantID)
}

// CreateAgentEvaluationSet saves example questions for an assistant the caller
// manages, at most maxSets of them.
func (s *Service) CreateAgentEvaluationSet(ctx context.Context, assistantID uuid.UUID, in NewEvaluationSet) (EvaluationSet, error) {
	if _, err := s.assistants.Managed(ctx, assistantID); err != nil {
		return EvaluationSet{}, err
	}
	in, err := in.checked()
	if err != nil {
		return EvaluationSet{}, err
	}
	n, err := s.store.CountEvaluationSets(ctx, assistantID)
	if err != nil {
		return EvaluationSet{}, err
	}
	if n >= maxSets {
		return EvaluationSet{}, fmt.Errorf("%w: an assistant has at most %d evaluation sets", assistant.ErrInvalidInput, maxSets)
	}
	now := s.now()
	set := EvaluationSet{ID: uuid.NewV7(), AssistantID: assistantID, Name: in.Name, Questions: in.Questions, CreatedAt: now, UpdatedAt: now}
	ev, err := s.setEvent(ctx, set)
	if err != nil {
		return EvaluationSet{}, err
	}
	return set, s.store.InsertEvaluationSet(ctx, set, ev)
}

// UpdateAgentEvaluationSet replaces a set's name and questions; evaluations
// started before keep the questions they had.
func (s *Service) UpdateAgentEvaluationSet(ctx context.Context, assistantID, setID uuid.UUID, in NewEvaluationSet) (EvaluationSet, error) {
	set, err := s.managedSet(ctx, assistantID, setID)
	if err != nil {
		return EvaluationSet{}, err
	}
	if in, err = in.checked(); err != nil {
		return EvaluationSet{}, err
	}
	set.Name, set.Questions, set.UpdatedAt = in.Name, in.Questions, s.now()
	ev, err := s.setEvent(ctx, set)
	if err != nil {
		return EvaluationSet{}, err
	}
	return set, s.store.UpdateAgentEvaluationSet(ctx, set, ev)
}

// DeleteAgentEvaluationSet deletes a set; its evaluations stay.
func (s *Service) DeleteAgentEvaluationSet(ctx context.Context, assistantID, setID uuid.UUID) error {
	set, err := s.managedSet(ctx, assistantID, setID)
	if err != nil {
		return err
	}
	ev, err := s.setEvent(ctx, set)
	if err != nil {
		return err
	}
	return s.store.DeleteAgentEvaluationSet(ctx, set.ID, ev)
}

// managedSet is a set of an assistant the caller manages; one of another
// assistant is ErrNotFound.
func (s *Service) managedSet(ctx context.Context, assistantID, setID uuid.UUID) (EvaluationSet, error) {
	if _, err := s.assistants.Managed(ctx, assistantID); err != nil {
		return EvaluationSet{}, err
	}
	set, err := s.store.EvaluationSet(ctx, setID)
	if err != nil {
		return EvaluationSet{}, err
	}
	if set.AssistantID != assistantID {
		return EvaluationSet{}, assistant.ErrNotFound
	}
	return set, nil
}

func (s *Service) setEvent(ctx context.Context, set EvaluationSet) (assistant.Event, error) {
	topics, err := managers(ctx, s.people, set.AssistantID)
	return assistant.Event{Type: assistant.EvaluationSetUpdated, ID: set.ID, Scope: "assistant", OwnerID: set.AssistantID, Topics: topics}, err
}

// checked trims the name and the questions and checks their bounds.
func (in NewEvaluationSet) checked() (NewEvaluationSet, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > maxName {
		return in, fmt.Errorf("%w: name: 1 to %d characters", assistant.ErrInvalidInput, maxName)
	}
	if len(in.Questions) == 0 || len(in.Questions) > maxQuestions {
		return in, fmt.Errorf("%w: questions: 1 to %d", assistant.ErrInvalidInput, maxQuestions)
	}
	questions := make([]string, len(in.Questions))
	for i, q := range in.Questions {
		questions[i] = strings.TrimSpace(q)
		if questions[i] == "" || utf8.RuneCountInString(questions[i]) > maxQuestion {
			return in, fmt.Errorf("%w: questions: each 1 to %d characters", assistant.ErrInvalidInput, maxQuestion)
		}
	}
	in.Questions = questions
	return in, nil
}

// StartAgentEvaluation compares two versions of an assistant the caller
// manages on a set's questions: each side, a saved version or a
// candidate, answers every question in the work role, paid by the
// assistant's owner (the organization for its own). It is audited.
func (s *Service) StartAgentEvaluation(ctx context.Context, assistantID uuid.UUID, in NewEvaluation) (Evaluation, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Evaluation{}, err
	}
	set, err := s.managedSet(ctx, assistantID, in.SetID)
	if err != nil {
		return Evaluation{}, err
	}
	e := Evaluation{
		ID: uuid.NewV7(), AssistantID: assistantID, SetID: set.ID, SetName: set.Name, Questions: set.Questions,
		State: StateRunning, StartedBy: p.UserID, CreatedAt: s.now(),
	}
	for i, choice := range in.Sides {
		if e.Sides[i], err = s.side(ctx, assistantID, choice); err != nil {
			return Evaluation{}, err
		}
	}
	ev, err := s.evaluationEvent(ctx, e)
	if err != nil {
		return Evaluation{}, err
	}
	if err := s.store.InsertEvaluation(ctx, e, s.perHour, ev); err != nil {
		return Evaluation{}, err
	}
	if err := s.queue.EnqueueEvaluation(ctx, e.ID); err != nil {
		// Nothing answers it: it goes, while its start still counts.
		return Evaluation{}, errors.Join(err, s.store.DeleteAgentEvaluation(context.WithoutCancel(ctx), e.ID, ev))
	}
	s.audit.Record(ctx, audit.Entry{
		Action: audit.AssistantEvaluated, Target: "evaluations/" + e.ID.String(), Details: map[string]string{
			"assistant": assistantID.String(), "set": set.ID.String(), "questions": fmt.Sprint(len(e.Questions)),
			"versions": versionsDetail(e.Sides), "models": e.Sides[0].Settings.Model + "," + e.Sides[1].Settings.Model,
		},
	})
	return e, nil
}

// versionsDetail names the sides' versions for the audit, 0 for a
// candidate.
func versionsDetail(sides [2]Side) string {
	return fmt.Sprintf("%d,%d", sides[0].Version, sides[1].Version)
}

// side is a side as it is now: a saved version's settings, or a
// candidate's, checked as the assistant module checks settings.
func (s *Service) side(ctx context.Context, assistantID uuid.UUID, c SideChoice) (Side, error) {
	switch {
	case (c.Version > 0) == (c.Candidate != nil):
		return Side{}, fmt.Errorf("%w: sides: each a version or a candidate", assistant.ErrInvalidInput)
	case c.Candidate != nil:
		v := *c.Candidate
		v.Instructions = strings.TrimSpace(v.Instructions)
		if _, ok := s.models.Catalog().Model(v.Provider, v.Model); !ok {
			return Side{}, fmt.Errorf("%w: candidate model: not one of listAssistantModels for its provider", assistant.ErrInvalidInput)
		}
		if utf8.RuneCountInString(v.Instructions) > maxInstructions {
			return Side{}, fmt.Errorf("%w: candidate instructions: at most %d characters", assistant.ErrInvalidInput, maxInstructions)
		}
		return Side{Settings: v}, nil
	}
	v, err := s.store.Version(ctx, assistantID, c.Version)
	if errors.Is(err, assistant.ErrNotFound) {
		return Side{}, fmt.Errorf("%w: sides: version %d is not saved", assistant.ErrInvalidInput, c.Version)
	}
	return Side{Version: c.Version, Settings: v}, err
}

func (s *Service) evaluationEvent(ctx context.Context, e Evaluation) (assistant.Event, error) {
	return evaluationEvent(ctx, s.people, e)
}

func evaluationEvent(ctx context.Context, people People, e Evaluation) (assistant.Event, error) {
	topics, err := managers(ctx, people, e.AssistantID)
	return assistant.Event{Type: assistant.EvaluationUpdated, ID: e.ID, Scope: "assistant", OwnerID: e.AssistantID, Topics: topics}, err
}

// Evaluations lists an assistant's evaluations, newest first, without
// their answers.
func (s *Service) Evaluations(ctx context.Context, assistantID uuid.UUID, cursor string, limit int) (Page[Evaluation], error) {
	if _, err := s.assistants.Managed(ctx, assistantID); err != nil {
		return Page[Evaluation]{}, err
	}
	before, err := idCursor(cursor)
	if err != nil {
		return Page[Evaluation]{}, err
	}
	limit = bounded(limit)
	items, err := s.store.Evaluations(ctx, assistantID, before, limit)
	if err != nil {
		return Page[Evaluation]{}, err
	}
	out := Page[Evaluation]{Items: items}
	if len(items) == limit {
		out.Next = items[len(items)-1].ID.String()
	}
	return out, nil
}

// Evaluation returns one evaluation with the answers so far.
func (s *Service) Evaluation(ctx context.Context, assistantID, id uuid.UUID) (Evaluation, error) {
	if _, err := s.assistants.Managed(ctx, assistantID); err != nil {
		return Evaluation{}, err
	}
	e, err := s.store.Evaluation(ctx, id)
	if err != nil {
		return Evaluation{}, err
	}
	if e.AssistantID != assistantID {
		return Evaluation{}, assistant.ErrNotFound
	}
	return e, nil
}

// DeleteAgentEvaluation deletes a finished evaluation; its runs stay for
// billing. A running one is ErrConflict.
func (s *Service) DeleteAgentEvaluation(ctx context.Context, assistantID, id uuid.UUID) error {
	e, err := s.Evaluation(ctx, assistantID, id)
	if err != nil {
		return err
	}
	if e.State == StateRunning {
		return fmt.Errorf("%w: the evaluation is still running", assistant.ErrConflict)
	}
	ev, err := s.evaluationEvent(ctx, e)
	if err != nil {
		return err
	}
	return s.store.DeleteAgentEvaluation(ctx, id, ev)
}
