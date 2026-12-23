// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package grouplinks_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/grouplinks"
)

var errBroken = errors.New("broken")

// brokenLink cannot read the links of one channel.
type brokenLink struct {
	*chattest.Store
	channelID uuid.UUID
}

func (s brokenLink) GroupLink(ctx context.Context, channelID, groupID uuid.UUID) (grouplinks.Link, error) {
	if channelID == s.channelID {
		return grouplinks.Link{}, errBroken
	}
	return s.Store.GroupLink(ctx, channelID, groupID)
}

// A channel whose people cannot be taken out keeps those of no other
// channel: the sweep goes on and reports it.
func TestTheSweepGoesOnPastAChannelThatFails(t *testing.T) {
	h := newHarness(t)
	owner, ownerID := h.Member()
	group, people := h.crowd(1)
	h.by.Creators[group] = ownerID
	var channelIDs []uuid.UUID
	for _, name := range []string{"one", "two", "three"} {
		c := h.Channel(owner, name, chat.KindPrivate)
		if _, err := h.links.Link(owner, c.ID, group, false); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Store.UnlinkGroup(t.Context(), c.ID, group); err != nil {
			t.Fatal(err)
		}
		channelIDs = append(channelIDs, c.ID)
	}
	n, err := grouplinks.New(h.Service, brokenLink{h.Store, channelIDs[0]}).Sweep(t.Context())
	if n != 2 || !errors.Is(err, errBroken) {
		t.Errorf("swept %d, %v, want the 2 of the other channels and the error", n, err)
	}
	for i, id := range channelIDs {
		if stayed := len(h.members(owner, id)) == 1+len(people); stayed != (i == 0) {
			t.Errorf("channel %d: the person stayed: %t", i, stayed)
		}
	}
}
