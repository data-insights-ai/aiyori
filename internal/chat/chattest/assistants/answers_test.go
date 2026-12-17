// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistants_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Answers starts with Bot an assistant in #general, which Ada posts in.
func TestAnswersHasAnAssistantInGeneral(t *testing.T) {
	t.Parallel()
	a := assistants.NewAnswers(t)
	kinds, err := a.Accounts.Kinds(a.Ada, []uuid.UUID{a.Bot, a.AdaID})
	if err != nil || kinds[a.Bot] != identity.KindAssistant || kinds[a.AdaID] != identity.KindPerson {
		t.Fatalf("kinds %v, %v", kinds, err)
	}
	m := a.Post(t, a.Ada, a.General, "hello", uuid.UUID{})
	if m.ChannelID != a.General {
		t.Errorf("posted in %s, want #general %s", m.ChannelID, a.General)
	}
}
