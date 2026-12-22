// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
)

var errDown = errors.New("database down")

// downGuests are the accounts while the lookup of guests fails.
type downGuests struct{ chat.Accounts }

func (downGuests) Guests(context.Context, []uuid.UUID) ([]uuid.UUID, error) { return nil, errDown }

// A lookup of who reads the conversation that fails is an error, not an
// answer without citations: the run tries again rather than dropping them.
func TestAFailedAudienceLookupIsNoEmptyListOfCitations(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	m := h.Post(ada, c.ID, "the plan")
	down := search.New(chat.NewService(h.Store, downGuests{h.Accounts}, h.Blobs), h.Store)
	if ids, err := down.Citable(ada, c.ID, []uuid.UUID{m.ID}); !errors.Is(err, errDown) {
		t.Errorf("citable %v, %v; want the failure", ids, err)
	}
	if ids, err := h.service.Citable(ada, c.ID, []uuid.UUID{m.ID}); err != nil || len(ids) != 1 {
		t.Errorf("citable %v, %v; want the message", ids, err)
	}
}

// The workspace search shows the words of a message made of cards, as the
// search of the channels does.
func TestTheWorkspaceSearchShowsTheTextOfCards(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	_, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Cards: []rich.Card{{Title: "Deployment finished"}}})
	if err != nil {
		t.Fatal(err)
	}
	page, err := h.service.SearchWorkspace(ada, search.WorkspaceQuery{Q: "deployment", Within: c.ID})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("found %+v, %v", page.Items, err)
	}
	if len(page.Items[0].Snippet) == 0 {
		t.Error("an empty snippet for the card")
	}
}
