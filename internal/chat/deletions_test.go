// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat_test

import (
	"maps"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// What someone deleted is told from what retention removed.
func TestDeletionsTellAPersonsFromRetentions(t *testing.T) {
	s := chattest.NewStack(t)
	ada, _ := s.Member()
	channel := s.Channel(ada, "plans", chat.KindPrivate).ID
	there, deleted, removed := s.Post(ada, channel, "a").ID, s.Post(ada, channel, "b").ID, uuid.NewV7()
	if err := s.Messages.Delete(ada, deleted); err != nil {
		t.Fatal(err)
	}
	got, err := s.Service.Deletions(t.Context(), []uuid.UUID{there, deleted, removed})
	if err != nil || !maps.Equal(got, map[uuid.UUID]bool{there: false, deleted: true}) {
		t.Errorf("got %v %v", got, err)
	}
}
