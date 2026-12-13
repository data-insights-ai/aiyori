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

// Feedback are the ports that keep the ratings, versions, sets and
// evaluations, and a person's of them.
type Feedback interface {
	feedback.Store
	feedback.History
}

// ratingsCases are what the feedback's store holds of the answers'
// ratings.
var ratingsCases = cases{
	{"an answer's run is read for its rating", ratedRuns},
	{"one rating per answer and person, replaced and deleted", savedRatings},
	{"a person's ratings are listed newest first, forgotten and deleted", ratingHistory},
}

// answered is a finished answer of bot's version 2 that ada asked for at
// minute.
func answered(t *testing.T, s Stores, ada, bot uuid.UUID, minute int) runs.Run {
	t.Helper()
	r := start(t, s, run(ada, bot, runs.TriggerMention, minute))
	done := at(minute)
	r.State, r.FinishedAt, r.AssistantVersion = chat.AnswerDone, &done, 2
	if err := s.Runs.FinishRun(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	return r
}

// rate stores rater's rating of r at minute.
func rate(t *testing.T, s Stores, r runs.Run, rater uuid.UUID, helpful bool, minute int) feedback.Rating {
	t.Helper()
	g := feedback.Rating{ID: uuid.NewV7(), AnswerID: r.ID, AssistantID: r.AssistantID, RaterID: rater, Version: 2, Helpful: helpful, RatedAt: at(minute)}
	if !helpful {
		g.Reason = feedback.ReasonWrong
	}
	if err := s.Feedback.SaveRating(t.Context(), g, nil); err != nil {
		t.Fatal(err)
	}
	return g
}

func ratingIDs(list []feedback.Rating) []uuid.UUID {
	out := make([]uuid.UUID, len(list))
	for i, g := range list {
		out[i] = g.ID
	}
	return out
}

func ratedRuns(t *testing.T, s Stores) {
	ctx, ada, bot := t.Context(), uuid.NewV7(), uuid.NewV7()
	r := answered(t, s, ada, bot, 1)
	got := must(s.Feedback.RatedRun(ctx, r.ID))(t)
	want := feedback.RatedRun{
		ID: r.ID, AssistantID: bot, ChannelID: r.ChannelID, RequestedBy: ada, Version: 2, Trigger: runs.TriggerMention, State: chat.AnswerDone,
	}
	if got != want {
		t.Errorf("the rated run: %+v", got)
	}
	if _, err := s.Feedback.RatedRun(ctx, uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an unknown run: %v", err)
	}
}

func savedRatings(t *testing.T, s Stores) {
	ctx, ada, bob, bot := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	r, other := answered(t, s, ada, bot, 1), answered(t, s, ada, bot, 2)
	first := rate(t, s, r, ada, true, 3)
	rate(t, s, r, bob, true, 3)
	rate(t, s, other, ada, true, 4)
	rate(t, s, r, ada, false, 5)
	got := must(s.Feedback.RatingsOf(ctx, ada, []uuid.UUID{r.ID}))(t)
	if len(got) != 1 || got[0].ID != first.ID || got[0].AnswerID != r.ID || got[0].AssistantID != bot || got[0].Version != 2 || got[0].Helpful ||
		got[0].Reason != feedback.ReasonWrong || !got[0].RatedAt.Equal(at(5)) {
		t.Errorf("ada's rating, replaced in place: %+v", got)
	}
	if got := must(s.Feedback.RatingsOf(ctx, ada, []uuid.UUID{r.ID, other.ID, uuid.NewV7()}))(t); len(got) != 2 {
		t.Errorf("ada's of three answers: %v", ratingIDs(got))
	}
	if err := s.Feedback.DeleteRating(ctx, r.ID, ada, nil); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Feedback.RatingsOf(ctx, ada, []uuid.UUID{r.ID}))(t); len(got) != 0 {
		t.Errorf("deleted: %v", ratingIDs(got))
	}
	if got := must(s.Feedback.RatingsOf(ctx, bob, []uuid.UUID{r.ID}))(t); len(got) != 1 {
		t.Errorf("bob's stays: %v", ratingIDs(got))
	}
	if err := s.Feedback.DeleteRating(ctx, r.ID, ada, nil); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("deleted again: %v", err)
	}
}

func ratingHistory(t *testing.T, s Stores) {
	ctx, ada, bob, bot := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	var mine []feedback.Rating
	for minute := 1; minute <= 3; minute++ {
		mine = append(mine, rate(t, s, answered(t, s, bob, bot, minute), ada, true, minute))
	}
	bobs := rate(t, s, answered(t, s, bob, bot, 4), bob, true, 30)
	if got := ratingIDs(must(s.Feedback.RatingsByRater(ctx, ada, uuid.Max(), 10))(t)); !equalIDs(got, mine[2].ID, mine[1].ID, mine[0].ID) {
		t.Errorf("ada's, newest first: %v", got)
	}
	if got := ratingIDs(must(s.Feedback.RatingsByRater(ctx, ada, mine[2].ID, 1))(t)); !equalIDs(got, mine[1].ID) {
		t.Errorf("one older than the third: %v", got)
	}
	if n := must(s.Feedback.ForgetRatersBefore(ctx, at(3), 1))(t); n != 1 {
		t.Errorf("one forgotten: %d", n)
	}
	if n := must(s.Feedback.ForgetRatersBefore(ctx, at(3), 10))(t); n != 1 {
		t.Errorf("the other before minute 3: %d", n)
	}
	if got := ratingIDs(must(s.Feedback.RatingsByRater(ctx, ada, uuid.Max(), 10))(t)); !equalIDs(got, mine[2].ID) {
		t.Errorf("ada's still named: %v", got)
	}
	if n := must(s.Feedback.DeleteRatingsOf(ctx, ada))(t); n != 1 {
		t.Errorf("ada's deleted: %d", n)
	}
	if got := ratingIDs(must(s.Feedback.RatingsByRater(ctx, bob, uuid.Max(), 10))(t)); !equalIDs(got, bobs.ID) {
		t.Errorf("bob's: %v", got)
	}
}
