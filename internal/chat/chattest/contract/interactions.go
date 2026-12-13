// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// interactionsCases are what chat.InteractionStore and forms.Store hold
// of buttons and forms and their answers.
var interactionsCases = cases{
	{"an interaction is stored, changed and deleted with its answers", interactions},
	{"answers are stored once per person, listed and summed up", interactionAnswers},
}

// interaction stores a form on a new message of ada's in c.
func interaction(t *testing.T, s Store, c chat.Channel, ada uuid.UUID, minute int) chat.Interaction {
	t.Helper()
	m := post(t, s, c.ID, ada, uuid.UUID{}, minute)
	i := chat.Interaction{MessageID: m.ID, UpdatedAt: at(minute), PerPerson: true, People: []uuid.UUID{ada},
		UI: rich.UI{Components: []rich.Component{{ID: "ok", Component: "Button", Label: "OK", Action: "ok"}}}}
	if err := s.InsertInteraction(t.Context(), i); err != nil {
		t.Fatal(err)
	}
	return i
}

func interactions(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	i, plain := interaction(t, s, c, ada, 2), post(t, s, c.ID, ada, uuid.UUID{}, 3)
	got := must(s.InteractionsOf(ctx, []uuid.UUID{i.MessageID, plain.ID}))(t)
	stored := got[i.MessageID]
	if len(got) != 1 || !reflect.DeepEqual(stored.UI, i.UI) || !stored.PerPerson || !slices.Equal(stored.People, i.People) || stored.ClosedAt != nil {
		t.Errorf("stored: %+v", got)
	}
	closed := at(5)
	err := s.InTx(ctx, func(ctx context.Context, tx chat.Store) error {
		locked, err := tx.(Store).InteractionForUpdate(ctx, i.MessageID)
		if err != nil {
			return err
		}
		locked.UI.Components[0].Label, locked.ClosedAt, locked.UpdatedAt = "Done", &closed, at(5)
		return tx.(Store).UpdateInteraction(ctx, locked)
	})
	if err != nil {
		t.Fatal(err)
	}
	changed := must(s.InteractionsOf(ctx, []uuid.UUID{i.MessageID}))(t)[i.MessageID]
	if changed.UI.Components[0].Label != "Done" || changed.ClosedAt == nil || !changed.ClosedAt.Equal(closed) || !changed.UpdatedAt.Equal(at(5)) {
		t.Errorf("changed: %+v", changed)
	}
	if _, err := s.InteractionForUpdate(ctx, plain.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a message without one: %v", err)
	}
	must(s.InsertInteractionAnswer(ctx, chat.InteractionAnswer{MessageID: i.MessageID, UserID: ada, Action: "ok", AnsweredAt: at(6)}))(t)
	if err := s.DeleteInteraction(ctx, i.MessageID); err != nil {
		t.Fatal(err)
	}
	if got := must(s.InteractionsOf(ctx, []uuid.UUID{i.MessageID}))(t); len(got) != 0 {
		t.Errorf("deleted: %+v", got)
	}
	if _, err := s.InteractionAnswerOf(ctx, i.MessageID, ada); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("its answer after the delete: %v", err)
	}
}

func interactionAnswers(t *testing.T, s Store) {
	ctx, ada, bob, eve := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	i, other := interaction(t, s, c, ada, 2), interaction(t, s, c, ada, 3)
	answer := func(messageID, user uuid.UUID, minute int) bool {
		t.Helper()
		return must(s.InsertInteractionAnswer(ctx, chat.InteractionAnswer{MessageID: messageID, UserID: user, Action: "ok",
			Values: map[string]rich.FieldValue{"note": {Text: "fine"}, "pick": {Selected: []string{"a"}}}, AnsweredAt: at(minute)}))(t)
	}
	if !answer(i.MessageID, bob, 4) || answer(i.MessageID, bob, 5) {
		t.Error("an answer is stored once per person")
	}
	answer(i.MessageID, eve, 6)
	answer(i.MessageID, ada, 7)
	got := must(s.InteractionAnswerOf(ctx, i.MessageID, bob))(t)
	if got.Action != "ok" || got.Values["note"].Text != "fine" || !slices.Equal(got.Values["pick"].Selected, []string{"a"}) || !got.AnsweredAt.Equal(at(4)) {
		t.Errorf("bob's answer: %+v", got)
	}
	if _, err := s.InteractionAnswerOf(ctx, other.MessageID, bob); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("no answer: %v", err)
	}
	byAccount := sorted(ada, bob, eve)
	if list := must(s.InteractionAnswers(ctx, i.MessageID, uuid.UUID{}, 10))(t); !slices.Equal(answerUsers(list), byAccount) {
		t.Errorf("answers by account: %v, want %v", answerUsers(list), byAccount)
	}
	if list := must(s.InteractionAnswers(ctx, i.MessageID, byAccount[0], 1))(t); !slices.Equal(answerUsers(list), byAccount[1:2]) {
		t.Errorf("one after the first: %v", answerUsers(list))
	}
	sums := must(s.AnswerSummaries(ctx, []uuid.UUID{i.MessageID, other.MessageID}, bob))(t)
	if sum := sums[i.MessageID]; len(sums) != 1 || sum.Count != 3 || sum.Last == nil || sum.Last.UserID != ada || sum.Mine == nil || sum.Mine.UserID != bob {
		t.Errorf("summaries: %+v", sums)
	}
}

func answerUsers(as []chat.InteractionAnswer) []uuid.UUID {
	out := make([]uuid.UUID, len(as))
	for i, a := range as {
		out[i] = a.UserID
	}
	return out
}
