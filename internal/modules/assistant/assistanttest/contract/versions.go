// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// versionsCases are what the feedback's store holds of an assistant's
// saved versions and what each did.
var versionsCases = cases{
	{"each saved version is kept and read", savedVersions},
	{"a version's results count its answers, failures, cost and ratings", versionResults},
	{"an assistant's feedback goes but its current version", deletedVersions},
}

// versioned stores an assistant's settings and changes them twice: three
// versions, the model naming each.
func versioned(t *testing.T, s Stores) assistant.Settings {
	t.Helper()
	in := settings(t, s, 1)
	for v, model := range []string{"two", "three"} {
		in.Model, in.UpdatedAt, in.Version = model, at(v+2), v+1
		if err := s.Assistants.UpdateSettings(t.Context(), in); err != nil {
			t.Fatal(err)
		}
	}
	in.Version = 3
	return in
}

func savedVersions(t *testing.T, s Stores) {
	ctx := t.Context()
	in := versioned(t, s)
	if got := must(s.Feedback.Version(ctx, in.AssistantID, 2))(t); got != (feedback.Version{Provider: "anthropic", Model: "two", Instructions: "Be brief."}) {
		t.Errorf("version 2: %+v", got)
	}
	if _, err := s.Feedback.Version(ctx, in.AssistantID, 4); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a version not saved: %v", err)
	}
	got := must(s.Feedback.VersionsOf(ctx, []uuid.UUID{in.AssistantID}))(t)
	if len(got) != 3 || got[0].Version != 1 || got[0].Model != "claude" || !got[0].CreatedAt.Equal(at(1)) || got[2].Version != 3 || got[2].Model != "three" ||
		got[2].AssistantID != in.AssistantID || !got[2].Web {
		t.Errorf("every version, oldest first: %+v", got)
	}
	other := settings(t, s, 1)
	if got := must(s.Feedback.VersionsOf(ctx, []uuid.UUID{in.AssistantID, other.AssistantID}))(t); len(got) != 4 {
		t.Errorf("two assistants': %+v", got)
	}
}

// versionRun is a finished run of bot's version v by trigger, failed or
// not, that cost cost.
func versionRun(t *testing.T, s Stores, bot uuid.UUID, v int, trigger runs.Trigger, state chat.AnswerState, cost float64) runs.Run {
	t.Helper()
	r := start(t, s, run(uuid.NewV7(), bot, trigger, 1))
	done := at(2)
	r.State, r.FinishedAt, r.AssistantVersion, r.Usage = state, &done, v, runs.Usage{CostUSD: cost}
	if err := s.Runs.FinishRun(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	return r
}

func versionResults(t *testing.T, s Stores) {
	ctx := t.Context()
	in := versioned(t, s)
	bot := in.AssistantID
	rated := versionRun(t, s, bot, 2, runs.TriggerMention, chat.AnswerDone, 0.5)
	versionRun(t, s, bot, 2, runs.TriggerDirect, chat.AnswerFailed, 0.25)
	versionRun(t, s, bot, 2, runs.TriggerEvaluation, chat.AnswerDone, 4)
	versionRun(t, s, bot, 2, runs.TriggerObserve, chat.AnswerDone, 4)
	versionRun(t, s, bot, 1, runs.TriggerMention, chat.AnswerDone, 1)
	for i, helpful := range []bool{true, false, false} {
		g := feedback.Rating{ID: uuid.NewV7(), AnswerID: rated.ID, AssistantID: bot, RaterID: uuid.NewV7(), Version: 2, Helpful: helpful, RatedAt: at(i)}
		if !helpful {
			g.Reason = feedback.ReasonWrong
		}
		if err := s.Feedback.SaveRating(ctx, g, nil); err != nil {
			t.Fatal(err)
		}
	}
	got := must(s.Feedback.VersionResults(ctx, bot, 3, 10))(t)
	if len(got) != 2 || got[0].Version != 2 || got[1].Version != 1 {
		t.Fatalf("the versions below 3, newest first: %+v", got)
	}
	v2 := got[0]
	if v2.Model != "two" || !v2.CreatedAt.Equal(at(2)) || v2.Answers != 2 || v2.Failed != 1 || v2.CostUSD != 0.75 || v2.Helpful != 1 || v2.Unhelpful != 2 ||
		v2.Reasons[feedback.ReasonWrong] != 2 || v2.Reasons[feedback.ReasonUnclear] != 0 {
		t.Errorf("version 2, an evaluation's and an observer's runs apart: %+v", v2)
	}
	if v1 := got[1]; v1.Answers != 1 || v1.CostUSD != 1 || v1.Helpful != 0 {
		t.Errorf("version 1: %+v", v1)
	}
	if got := must(s.Feedback.VersionResults(ctx, bot, 4, 1))(t); len(got) != 1 || got[0].Version != 3 || got[0].Answers != 0 {
		t.Errorf("the newest, at most one: %+v", got)
	}
}

func deletedVersions(t *testing.T, s Stores) {
	ctx := t.Context()
	in, other := versioned(t, s), versioned(t, s)
	if err := s.Feedback.DeleteAssistantFeedback(ctx, []uuid.UUID{in.AssistantID}); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Feedback.VersionsOf(ctx, []uuid.UUID{in.AssistantID}))(t); len(got) != 1 || got[0].Version != 3 {
		t.Errorf("the current version stays: %+v", got)
	}
	if got := must(s.Feedback.VersionsOf(ctx, []uuid.UUID{other.AssistantID}))(t); len(got) != 3 {
		t.Errorf("another assistant's: %+v", got)
	}
}
