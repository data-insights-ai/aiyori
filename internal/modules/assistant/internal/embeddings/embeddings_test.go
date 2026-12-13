// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package embeddings

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/search"
)

// The index embeds a channel's messages by author in the order they came,
// and sets apart those without text. (The search on its ports is tested
// with the module's world, in workspace_test.go of package assistant.)
func TestThePassGroupsByChannelAndAuthor(t *testing.T) {
	general, ada, bob := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	queued := []search.Queued{
		{ChannelID: general, AuthorID: bob, Version: 1}, {ChannelID: general, AuthorID: ada, Version: 1},
		{ChannelID: general, AuthorID: bob, Version: 2}, {ChannelID: general, AuthorID: ada},
	}
	groups, order, empty := pairs(queued)
	if want := []search.Pair{{ChannelID: general, AuthorID: bob}, {ChannelID: general, AuthorID: ada}}; !slices.Equal(order, want) {
		t.Errorf("order %v, want %v", order, want)
	}
	if len(groups[order[0]]) != 2 || len(groups[order[1]]) != 1 || len(empty) != 1 {
		t.Errorf("groups %v, empty %v", groups, empty)
	}
	if embedRunes(0) != 3*8192 || embedRunes(512) != 1536 {
		t.Errorf("runes %d, %d", embedRunes(0), embedRunes(512))
	}
}
