// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// The stack posts in a channel, as a part's test starts.
func TestTheStackPostsInAChannel(t *testing.T) {
	t.Parallel()
	s := chattest.NewStack(t)
	ctx, _ := s.Member()
	c := s.Channel(ctx, "design", chat.KindPublic)
	if m := s.Post(ctx, c.ID, "hello"); m.ChannelID != c.ID {
		t.Fatalf("posted in %s, want %s", m.ChannelID, c.ID)
	}
}
