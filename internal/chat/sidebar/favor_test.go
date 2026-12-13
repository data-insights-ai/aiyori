// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sidebar_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/sidebar"
)

// An import's favorites go after the person's own, once; a conversation
// they placed elsewhere stays there.
func TestFavoritesAreAddedOnceAndThePersonsPlaceWins(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	plans := h.Channel(ada, "plans", chat.KindPublic)
	sections := sidebar.DefaultSections()
	sections = slices.Insert(sections, 1, sidebar.Section{Kind: sidebar.SectionCustom, Name: "Work", Sort: sidebar.SortRecent, ChannelIDs: []uuid.UUID{plans.ID}})
	if _, err := h.service.SetMySidebar(ada, sections, nil); err != nil {
		t.Fatal(err)
	}
	favor := func() {
		t.Helper()
		err := chat.InTxAs(t.Context(), h.Kernel(), func(ctx context.Context, tx sidebar.Store, events *chat.Events) error {
			return sidebar.Favor(ctx, tx, events, h.Now, adaID, []uuid.UUID{general.ID, plans.ID})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	favor()
	favor()
	sb, err := h.service.MySidebar(ada)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sb.Sections[0].ChannelIDs, []uuid.UUID{general.ID}) || !slices.Equal(sb.Sections[1].ChannelIDs, []uuid.UUID{plans.ID}) {
		t.Errorf("the sidebar: %+v", sb.Sections)
	}
}
