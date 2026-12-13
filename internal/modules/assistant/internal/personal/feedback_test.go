// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package personal

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
)

type accountList []identity.User

func (l accountList) AssistantAccounts(context.Context) ([]identity.User, error) { return l, nil }

func TestCompliancesViewOfAPersonsRatings(t *testing.T) {
	t.Parallel()
	runs := assistanttest.NewRuns()
	store := assistanttest.NewFeedback(runs, assistanttest.NewStore())
	ada, answer := uuid.NewV7(), uuid.NewV7()
	at := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	if err := store.SaveRating(t.Context(), feedback.Rating{
		ID: uuid.NewV7(), AnswerID: answer, RaterID: ada, Version: 3, Reason: feedback.ReasonUnclear, RatedAt: at,
	}, nil); err != nil {
		t.Fatal(err)
	}
	view := FeedbackRecords{Records: feedback.NewRecords(store)}
	got, err := view.RatingsOf(t.Context(), ada)
	if err != nil || len(got) != 1 || got[0].AnswerID != answer || got[0].Version != 3 || got[0].Reason != "unclear" || got[0].Helpful {
		t.Fatalf("ratings %+v, %v", got, err)
	}
	if n, err := view.ForgetRatersBefore(t.Context(), at.Add(time.Second)); err != nil || n != 1 {
		t.Errorf("forgot %d, %v", n, err)
	}
	if err := view.EraseRatings(t.Context(), ada); err != nil {
		t.Fatal(err)
	}
	if got, _ := view.RatingsOf(t.Context(), ada); len(got) != 0 {
		t.Errorf("left %+v", got)
	}
}

// Only the person's own assistants' versions are theirs: the
// organization's and another person's stay out of their export and
// their erasure.
func TestCompliancesViewOfAPersonsAssistants(t *testing.T) {
	t.Parallel()
	settings := assistanttest.NewStore()
	store := assistanttest.NewFeedback(assistanttest.NewRuns(), settings)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	mine, bobs, org := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for _, id := range []uuid.UUID{mine, bobs, org} {
		s := assistant.Settings{AssistantID: id, Provider: "anthropic", Model: "claude-sonnet-5-5", Instructions: "Be brief.", Version: 1}
		if err := settings.InsertSettings(t.Context(), s); err != nil {
			t.Fatal(err)
		}
		s.Instructions = "Be kind."
		if err := settings.UpdateSettings(t.Context(), s); err != nil {
			t.Fatal(err)
		}
	}
	view := FeedbackRecords{Records: feedback.NewRecords(store), Accounts: accountList{
		{ID: mine, Kind: identity.KindAssistant, OwnerID: &ada}, {ID: bobs, Kind: identity.KindAssistant, OwnerID: &bob},
		{ID: org, Kind: identity.KindAssistant},
	}}
	got, err := view.AssistantFeedbackOf(t.Context(), ada)
	if err != nil || len(got.Versions) != 2 || got.Versions[0].AssistantID != mine || got.Versions[1].Instructions != "Be kind." {
		t.Fatalf("export %+v, %v", got, err)
	}
	owned, err := view.OwnedAssistants(t.Context(), ada)
	if err != nil || len(owned) != 1 || owned[0] != mine {
		t.Fatalf("owned %v, %v", owned, err)
	}
	if err := view.EraseAssistantFeedback(t.Context(), owned); err != nil {
		t.Fatal(err)
	}
	if v := settings.Versions(mine); len(v) != 1 || v[0] != 2 {
		t.Errorf("ada's assistant keeps %v", v)
	}
	for _, id := range []uuid.UUID{bobs, org} {
		if v := settings.Versions(id); len(v) != 2 {
			t.Errorf("another's assistant keeps %v", v)
		}
	}
}
