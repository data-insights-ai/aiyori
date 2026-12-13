// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package feedback_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// assistants is the assistant service as feedback asks it: the owner and
// admins manage the assistants of store, a person's when owner is set.
type assistants struct {
	store *assistanttest.Store
	owner map[uuid.UUID]*uuid.UUID
}

func (a assistants) Managed(ctx context.Context, id uuid.UUID) (assistant.Assistant, error) {
	p, _ := identity.PrincipalFrom(ctx)
	owner, ok := a.owner[id]
	if !ok {
		return assistant.Assistant{}, assistant.ErrNotFound
	}
	settings, err := a.store.Settings(ctx, id)
	if err != nil {
		return assistant.Assistant{}, err
	}
	if !p.ActsAsAdmin() && (owner == nil || *owner != p.UserID) {
		return assistant.Assistant{}, assistant.ErrForbidden
	}
	return assistant.Assistant{ID: id, OwnerID: owner, Settings: settings}, nil
}

// people know the assistants' accounts and the admins.
type people struct {
	accounts map[uuid.UUID]identity.User
	admins   []uuid.UUID
}

func (p people) AssistantAccount(_ context.Context, id uuid.UUID) (identity.User, error) {
	if u, ok := p.accounts[id]; ok {
		return u, nil
	}
	return identity.User{}, identity.ErrNotFound
}

func (p people) AdminIDs(context.Context) ([]uuid.UUID, error) { return p.admins, nil }

// messages lets readers read the answers.
type messages map[uuid.UUID][]uuid.UUID

func (m messages) Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error) {
	p, _ := identity.PrincipalFrom(ctx)
	if slices.Contains(m[id], p.UserID) {
		return chat.MessageView{}, nil
	}
	return chat.MessageView{}, chat.ErrNotFound
}

type recorder struct{ entries []audit.Entry }

func (r *recorder) Record(_ context.Context, e audit.Entry) { r.entries = append(r.entries, e) }

type fixture struct {
	service  *feedback.Service
	runs     *assistanttest.Runs
	settings *assistanttest.Store
	data     *assistanttest.Feedback
	queue    *assistanttest.Evaluations
	audit    *recorder
	people   people
	messages messages
	// ada owns helper; bob reads its answers; admin is the admin; org is
	// the organization's assistant.
	ada, bob, admin, helper, org uuid.UUID
	now                          time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{
		runs: assistanttest.NewRuns(), settings: assistanttest.NewStore(), queue: &assistanttest.Evaluations{}, audit: &recorder{},
		messages: messages{}, ada: uuid.NewV7(), bob: uuid.NewV7(), admin: uuid.NewV7(), helper: uuid.NewV7(), org: uuid.NewV7(),
		now: time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC),
	}
	f.data = assistanttest.NewFeedback(f.runs, f.settings)
	f.people = people{admins: []uuid.UUID{f.admin}, accounts: map[uuid.UUID]identity.User{
		f.helper: {ID: f.helper, DisplayName: "Helper", Kind: identity.KindAssistant, OwnerID: &f.ada},
		f.org:    {ID: f.org, DisplayName: "Desk", Kind: identity.KindAssistant},
	}}
	for _, id := range []uuid.UUID{f.helper, f.org} {
		settings := assistant.Settings{AssistantID: id, Provider: "anthropic", Model: "claude-sonnet-5-5", Instructions: "Be brief.", Version: 1}
		if err := f.settings.InsertSettings(t.Context(), settings); err != nil {
			t.Fatal(err)
		}
	}
	f.service = feedback.NewService(feedback.Ports{
		Store: f.data, Assistants: assistants{store: f.settings, owner: map[uuid.UUID]*uuid.UUID{f.helper: &f.ada, f.org: nil}},
		Messages: f.messages, People: f.people, Models: assistanttest.TestModels, Queue: f.queue, Audit: f.audit,
		EvaluationsPerHour: 2, Now: func() time.Time { return f.now },
	})
	return f
}

func (f *fixture) as(id uuid.UUID) context.Context {
	role := identity.RoleMember
	if id == f.admin {
		role = identity.RoleAdmin
	}
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: role, SessionID: uuid.NewV7()})
}

// beKind makes helper's version 1 a kind Haiku.
func (f *fixture) beKind(t *testing.T) {
	t.Helper()
	kind := assistant.Settings{AssistantID: f.helper, Provider: "anthropic", Model: "claude-haiku-5", Instructions: "Be kind.", Version: 1}
	if err := f.settings.UpdateSettings(t.Context(), kind); err != nil {
		t.Fatal(err)
	}
}

// answer records a done run of helper in a channel that bob reads.
func (f *fixture) answer(t *testing.T, assistantID uuid.UUID, version int, trigger runs.Trigger, state chat.AnswerState) runs.Run {
	t.Helper()
	r := runs.Run{
		ID: uuid.NewV7(), AssistantID: assistantID, ChannelID: uuid.NewV7(), RequestedBy: f.ada, Trigger: trigger,
		Payer: runs.PayerChannel, StartedAt: f.now,
	}
	if _, err := f.runs.StartRun(t.Context(), r, 100); err != nil {
		t.Fatal(err)
	}
	r.State, r.AssistantVersion, r.Usage = state, version, runs.Usage{CostUSD: 0.25}
	if err := f.runs.FinishRun(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	f.messages[r.ID] = []uuid.UUID{f.ada, f.bob}
	return r
}

func TestAPersonRatesAnAnswerTheyRead(t *testing.T) {
	f := newFixture(t)
	run := f.answer(t, f.helper, 1, runs.TriggerMention, chat.AnswerDone)
	r, err := f.service.Rate(f.as(f.bob), run.ID, feedback.NewRating{Reason: feedback.ReasonIncomplete})
	if err != nil {
		t.Fatal(err)
	}
	if r.Version != 1 || r.AssistantID != f.helper || r.RaterID != f.bob || r.Helpful || r.Reason != feedback.ReasonIncomplete {
		t.Errorf("rating %+v", r)
	}
	// Rating again replaces it.
	if _, err := f.service.Rate(f.as(f.bob), run.ID, feedback.NewRating{Helpful: true}); err != nil {
		t.Fatal(err)
	}
	if all := f.data.Ratings(); len(all) != 1 || !all[0].Helpful || all[0].Reason != "" {
		t.Errorf("ratings %+v", all)
	}
	// The rater hears which answer; the owner only that the results of
	// the assistant changed.
	evs := f.data.Events()
	rated, results := evs[0], evs[1]
	if rated.Type != assistant.AnswerRated || rated.ID != run.ID || !slices.Equal(rated.Topics, []string{chat.UserTopic(f.bob)}) {
		t.Errorf("to the rater %+v", rated)
	}
	if results.Type != assistant.ResultsUpdated || results.ID != f.helper || !slices.Equal(results.Topics, []string{chat.UserTopic(f.ada)}) {
		t.Errorf("to the owner %+v", results)
	}
	other := uuid.NewV7()
	mine, err := f.service.MyRatings(f.as(f.bob), []uuid.UUID{run.ID, other})
	if err != nil || len(mine) != 1 || mine[0].AnswerID != run.ID {
		t.Errorf("mine %+v, %v", mine, err)
	}
	if mine, _ := f.service.MyRatings(f.as(f.ada), []uuid.UUID{run.ID}); len(mine) != 0 {
		t.Errorf("someone else's %+v", mine)
	}
	for _, ids := range [][]uuid.UUID{nil, make([]uuid.UUID, 201)} {
		if _, err := f.service.MyRatings(f.as(f.bob), ids); !errors.Is(err, assistant.ErrInvalidInput) {
			t.Errorf("%d ids: %v", len(ids), err)
		}
	}
	if err := f.service.Unrate(f.as(f.bob), run.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.service.Unrate(f.as(f.bob), run.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("again: %v", err)
	}
}

func TestOnlyAReadableDoneAnswerIsRated(t *testing.T) {
	f := newFixture(t)
	done := f.answer(t, f.helper, 1, runs.TriggerMention, chat.AnswerDone)
	writing := f.answer(t, f.helper, 1, runs.TriggerMention, chat.AnswerWriting)
	decision := f.answer(t, f.helper, 1, runs.TriggerObserve, chat.AnswerDone)
	command := f.answer(t, f.helper, 1, runs.TriggerCommand, chat.AnswerDone)
	// ada asked, then left the channel: she reads the answer no more.
	left := f.answer(t, f.helper, 1, runs.TriggerMention, chat.AnswerDone)
	f.messages[left.ID] = []uuid.UUID{f.bob}
	stranger := uuid.NewV7()
	cases := []struct {
		name   string
		who    uuid.UUID
		answer uuid.UUID
		in     feedback.NewRating
		want   error
	}{
		{"unreadable", stranger, done.ID, feedback.NewRating{Helpful: true}, assistant.ErrNotFound},
		{"unknown", f.bob, uuid.NewV7(), feedback.NewRating{Helpful: true}, assistant.ErrNotFound},
		{"still writing", f.bob, writing.ID, feedback.NewRating{Helpful: true}, assistant.ErrConflict},
		{"an observer's decision", f.bob, decision.ID, feedback.NewRating{Helpful: true}, assistant.ErrNotFound},
		{"someone else's command", f.bob, command.ID, feedback.NewRating{Helpful: true}, assistant.ErrNotFound},
		{"asked, then left", f.ada, left.ID, feedback.NewRating{Helpful: true}, assistant.ErrNotFound},
		{"a reason for a helpful one", f.bob, done.ID, feedback.NewRating{Helpful: true, Reason: feedback.ReasonWrong}, assistant.ErrInvalidInput},
		{"an unknown reason", f.bob, done.ID, feedback.NewRating{Reason: "boring"}, assistant.ErrInvalidInput},
		{"an assistant", f.org, done.ID, feedback.NewRating{Helpful: true}, assistant.ErrForbidden},
	}
	for _, c := range cases {
		if _, err := f.service.Rate(f.as(c.who), c.answer, c.in); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	// Whoever asked a slash command rates its private answer.
	if _, err := f.service.Rate(f.as(f.ada), command.ID, feedback.NewRating{Helpful: true}); err != nil {
		t.Errorf("own command: %v", err)
	}
}

func TestTheOwnerSeesEachVersionsResultsWithoutNames(t *testing.T) {
	f := newFixture(t)
	f.beKind(t)
	first := f.answer(t, f.helper, 1, runs.TriggerMention, chat.AnswerDone)
	f.answer(t, f.helper, 1, runs.TriggerDirect, chat.AnswerFailed)
	second := f.answer(t, f.helper, 2, runs.TriggerMention, chat.AnswerDone)
	f.answer(t, f.helper, 2, runs.TriggerEvaluation, chat.AnswerDone)
	for _, rate := range []struct {
		who, answer uuid.UUID
		in          feedback.NewRating
	}{
		{f.bob, first.ID, feedback.NewRating{Reason: feedback.ReasonWrong}},
		{f.ada, first.ID, feedback.NewRating{}},
		{f.bob, second.ID, feedback.NewRating{Helpful: true}},
	} {
		if _, err := f.service.Rate(f.as(rate.who), rate.answer, rate.in); err != nil {
			t.Fatal(err)
		}
	}
	page, err := f.service.Versions(f.as(f.ada), f.helper, "", 0)
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("versions %+v, %v", page, err)
	}
	v2, v1 := page.Items[0], page.Items[1]
	if v2.Version != 2 || !v2.Current || v2.Model != "claude-haiku-5" || v2.Answers != 1 || v2.Helpful != 1 || v2.CostUSD != 0.25 {
		t.Errorf("version 2 %+v", v2)
	}
	if v1.Current || v1.Answers != 2 || v1.Failed != 1 || v1.Unhelpful != 2 || v1.Reasons[feedback.ReasonWrong] != 1 || v1.Instructions != "Be brief." {
		t.Errorf("version 1 %+v", v1)
	}
	if _, err := f.service.Versions(f.as(f.bob), f.helper, "", 0); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("a reader: %v", err)
	}
	if page, _ := f.service.Versions(f.as(f.ada), f.helper, "", 1); page.Next != "2" {
		t.Errorf("first page %+v", page)
	}
	if page, _ := f.service.Versions(f.as(f.ada), f.helper, "2", 1); len(page.Items) != 1 || page.Items[0].Version != 1 {
		t.Errorf("second page %+v", page)
	}
}

func TestRatingsAreTheirRatersPersonalData(t *testing.T) {
	f := newFixture(t)
	records := feedback.NewRecords(f.data)
	run := f.answer(t, f.helper, 1, runs.TriggerMention, chat.AnswerDone)
	for _, who := range []uuid.UUID{f.ada, f.bob} {
		if _, err := f.service.Rate(f.as(who), run.ID, feedback.NewRating{Helpful: true}); err != nil {
			t.Fatal(err)
		}
	}
	mine, err := records.RatingsBy(t.Context(), f.bob)
	if err != nil || len(mine) != 1 || mine[0].RaterID != f.bob {
		t.Fatalf("export %+v, %v", mine, err)
	}
	if err := records.Erase(t.Context(), f.bob); err != nil {
		t.Fatal(err)
	}
	if left := f.data.Ratings(); len(left) != 1 || left[0].RaterID != f.ada {
		t.Errorf("after the erasure %+v", left)
	}
	n, err := records.ForgetBefore(t.Context(), f.now.Add(time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("forgot %d, %v", n, err)
	}
	// Past retention it counts on without a name.
	left := f.data.Ratings()
	if len(left) != 1 || left[0].RaterID != (uuid.UUID{}) {
		t.Errorf("after retention %+v", left)
	}
	if page, _ := f.service.Versions(f.as(f.ada), f.helper, "", 0); page.Items[0].Helpful != 1 {
		t.Errorf("results %+v", page.Items)
	}
}
