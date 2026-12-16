// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package feedback

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Service answers the operations of feedback, tagged assistant: rating an
// answer, an assistant's results per version, its evaluation sets and
// evaluations.
type Service struct {
	store      Store
	assistants Assistants
	messages   Messages
	people     People
	models     assistant.Models
	queue      Queue
	audit      assistant.Audit
	perHour    int
	now        func() time.Time
}

// Ports are what a Service works on.
type Ports struct {
	Store      Store
	Assistants Assistants
	Messages   Messages
	People     People
	Models     assistant.Models
	Queue      Queue
	// Audit records the evaluations started; nil records nothing.
	Audit assistant.Audit
	// EvaluationsPerHour is how many evaluations one person starts in an
	// hour (assistant.Limits).
	EvaluationsPerHour int
	// Now is the clock, time.Now when nil; tests set it.
	Now func() time.Time
}

// NewService returns the service on its ports.
func NewService(p Ports) *Service {
	s := &Service{
		store: p.Store, assistants: p.Assistants, messages: p.Messages, people: p.People, models: p.Models,
		queue: p.Queue, audit: p.Audit, perHour: p.EvaluationsPerHour, now: p.Now,
	}
	if s.audit == nil {
		s.audit = noAudit{}
	}
	if s.now == nil {
		s.now = time.Now
	}
	return s
}

// rated are the triggers whose answer a person reads and may rate: an
// observer's decision and an evaluation's answers are no such answer.
var rated = []runs.Trigger{
	runs.TriggerMention, runs.TriggerDirect, runs.TriggerCommand, runs.TriggerObserveReply,
	runs.TriggerFollowUp, runs.TriggerTask, runs.TriggerEventRule, runs.TriggerMeeting, runs.TriggerWorkflow,
}

// Rate stores the caller's rating of a done answer they may read: one in
// a conversation they read, or the private answer of their own slash
// command. Rating again replaces it; an assistant rates none. Any other answer
// is ErrNotFound, so a rating reveals nothing the caller could not read.
func (s *Service) Rate(ctx context.Context, answerID uuid.UUID, in NewRating) (Rating, error) {
	p, run, err := s.ratable(ctx, answerID)
	if err != nil {
		return Rating{}, err
	}
	if run.State != chat.AnswerDone {
		return Rating{}, fmt.Errorf("%w: the answer is not done", assistant.ErrConflict)
	}
	if err := in.check(); err != nil {
		return Rating{}, err
	}
	r := Rating{
		ID: uuid.NewV7(), AnswerID: run.ID, AssistantID: run.AssistantID, RaterID: p.UserID, Version: run.Version,
		Helpful: in.Helpful, Reason: in.Reason, RatedAt: s.now(),
	}
	evs, err := s.rated(ctx, run, p.UserID)
	if err != nil {
		return Rating{}, err
	}
	return r, s.store.SaveRating(ctx, r, evs)
}

// Unrate takes the caller's rating of an answer back; ErrNotFound when
// there is none.
func (s *Service) Unrate(ctx context.Context, answerID uuid.UUID) error {
	p, run, err := s.ratable(ctx, answerID)
	if err != nil {
		return err
	}
	evs, err := s.rated(ctx, run, p.UserID)
	if err != nil {
		return err
	}
	return s.store.DeleteRating(ctx, answerID, p.UserID, evs)
}

func (in NewRating) check() error {
	switch {
	case in.Reason == "":
		return nil
	case in.Helpful:
		return fmt.Errorf("%w: reason: only for an answer that did not help", assistant.ErrInvalidInput)
	case !slices.Contains(Reasons, in.Reason):
		return fmt.Errorf("%w: reason: one of wrong, incomplete, unclear, offTopic, other", assistant.ErrInvalidInput)
	}
	return nil
}

// ratable is the run of an answer the caller may rate.
func (s *Service) ratable(ctx context.Context, answerID uuid.UUID) (identity.Principal, RatedRun, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, RatedRun{}, err
	}
	// Only an assistant has an assistant account; it rates no answer.
	if _, err := s.people.AssistantAccount(ctx, p.UserID); err == nil {
		return identity.Principal{}, RatedRun{}, assistant.ErrForbidden
	}
	run, err := s.store.RatedRun(ctx, answerID)
	if err != nil {
		return identity.Principal{}, RatedRun{}, err
	}
	if !slices.Contains(rated, run.Trigger) || !s.reads(ctx, p, run) {
		return identity.Principal{}, RatedRun{}, assistant.ErrNotFound
	}
	return p, run, nil
}

// reads tells whether the caller may read the answer now: a slash
// command's private answer is its requester's alone; every other answer
// is a message, which chat must let them read, so one who left its
// conversation reads it no more.
func (s *Service) reads(ctx context.Context, p identity.Principal, run RatedRun) bool {
	if run.Trigger == runs.TriggerCommand {
		return run.RequestedBy == p.UserID
	}
	_, err := s.messages.Message(ctx, run.ID)
	return err == nil
}

// rated are the events of a changed rating: answer.rated, naming the
// answer, to the rater alone; assistant_results.updated, naming only the
// assistant, to whoever manages it, so they learn that its results
// changed and not which answer was rated.
func (s *Service) rated(ctx context.Context, run RatedRun, rater uuid.UUID) ([]assistant.Event, error) {
	topics, err := managers(ctx, s.people, run.AssistantID)
	if err != nil {
		return nil, err
	}
	return []assistant.Event{
		{Type: assistant.AnswerRated, ID: run.ID, Scope: "assistant", OwnerID: run.AssistantID, Topics: []string{chat.UserTopic(rater)}},
		{Type: assistant.ResultsUpdated, ID: run.AssistantID, Scope: "assistant", Topics: topics},
	}, nil
}

// managers are the topics of whoever manages an assistant: its owner, or
// every admin for the organization's.
func managers(ctx context.Context, people People, assistantID uuid.UUID) ([]string, error) {
	account, err := people.AssistantAccount(ctx, assistantID)
	if err != nil {
		return nil, err
	}
	if account.OwnerID != nil {
		return []string{chat.UserTopic(*account.OwnerID)}, nil
	}
	admins, err := people.AdminIDs(ctx)
	if err != nil {
		return nil, err
	}
	topics := make([]string, len(admins))
	for i, id := range admins {
		topics[i] = chat.UserTopic(id)
	}
	return topics, nil
}

// A page of every list holds defaultPage items unless the caller asks
// for up to maxPage (the contract's Limit).
const (
	defaultPage = 50
	maxPage     = 200
)

// MyRatings returns the caller's ratings of the answers named, at most
// maxPage of them: the web app asks for the answers it shows. They are
// the caller's own, so no channel access is checked.
func (s *Service) MyRatings(ctx context.Context, answerIDs []uuid.UUID) ([]Rating, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	if len(answerIDs) == 0 || len(answerIDs) > maxPage {
		return nil, fmt.Errorf("%w: answerId: 1 to %d", assistant.ErrInvalidInput, maxPage)
	}
	return s.store.RatingsOf(ctx, p.UserID, answerIDs)
}

// Versions lists an assistant's versions, newest first, with how each
// did, to whoever manages it; ratings without who gave them.
func (s *Service) Versions(ctx context.Context, assistantID uuid.UUID, cursor string, limit int) (Page[VersionResult], error) {
	a, err := s.assistants.Managed(ctx, assistantID)
	if err != nil {
		return Page[VersionResult]{}, err
	}
	before := a.Version + 1
	if cursor != "" {
		if before, err = strconv.Atoi(cursor); err != nil || before < 1 {
			return Page[VersionResult]{}, fmt.Errorf("%w: cursor", assistant.ErrInvalidInput)
		}
	}
	limit = bounded(limit)
	items, err := s.store.VersionResults(ctx, assistantID, before, limit)
	if err != nil {
		return Page[VersionResult]{}, err
	}
	for i := range items {
		items[i].Current = items[i].Version == a.Version
	}
	out := Page[VersionResult]{Items: items}
	if len(items) == limit {
		out.Next = strconv.Itoa(items[len(items)-1].Version)
	}
	return out, nil
}

func bounded(limit int) int {
	switch {
	case limit <= 0:
		return defaultPage
	case limit > maxPage:
		return maxPage
	}
	return limit
}

// idCursor is the id a page starts below: the largest for the first.
func idCursor(cursor string) (uuid.UUID, error) {
	if cursor == "" {
		return uuid.Max(), nil
	}
	id, err := uuid.Parse(cursor)
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("%w: cursor", assistant.ErrInvalidInput)
	}
	return id, nil
}

type noAudit struct{}

func (noAudit) Record(context.Context, audit.Entry) {}
