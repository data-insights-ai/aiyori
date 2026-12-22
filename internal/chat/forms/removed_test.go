// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package forms_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// A removal that commits after an answer's or a change's checks, and
// before it writes, refuses it: who was taken out of the channel answers
// no form and changes none there.
func TestAMemberRemovedMeanwhileAnswersAndChangesNoForm(t *testing.T) {
	a := assistants.NewAnswers(t)
	m := postForm(t, a, chat.NewInteraction{PerPerson: true})
	a.Store.RemoveOnWrite(t, m.ChannelID, a.BobID)
	_, err := a.Forms.AnswerInteraction(a.Bob, m.ID, "approve", map[string]rich.FieldValue{"reason": {Text: "fine"}})
	if err == nil || !errors.Is(err, chat.ErrForbidden) && !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("bob, removed, answers: %v", err)
	}
	answers, err := a.Store.InteractionAnswers(t.Context(), m.ID, uuid.UUID{}, 10)
	if err != nil || len(answers) != 0 {
		t.Errorf("answers %+v, %v; want none", answers, err)
	}
	a.Store.RemoveOnWrite(t, m.ChannelID, a.AdaID)
	_, err = a.Forms.UpdateInteraction(a.Ada, m.ID, chat.InteractionChange{Close: true})
	if err == nil || !errors.Is(err, chat.ErrForbidden) && !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("ada, removed, closes her form: %v", err)
	}
}
