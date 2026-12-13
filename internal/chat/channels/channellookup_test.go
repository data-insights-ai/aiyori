// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels_test

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Channels names the channels asked for that the caller reads, in one
// read: theirs and every public one; another's private channel, one of
// no id and one outside a limited key's channels are left out, so an id
// reveals nothing.
func TestChannelsNameOnlyWhatTheCallerReads(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	open := h.Channel(ada, "open", chat.KindPublic)
	adas := h.Channel(ada, "adas-secret", chat.KindPrivate)
	bobs := h.Channel(bob, "bobs-room", chat.KindPrivate)
	got, err := h.Channels.Channels(bob, []uuid.UUID{open.ID, adas.ID, bobs.ID, uuid.NewV7()})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range got {
		names = append(names, c.Name)
		if c.ID == open.ID && c.Role != "" {
			t.Errorf("bob is not in #open, yet has role %q", c.Role)
		}
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"bobs-room", "open"}) {
		t.Errorf("bob reads %v, want bobs-room and open", names)
	}
	p, err := identity.PrincipalFrom(bob)
	if err != nil {
		t.Fatal(err)
	}
	p.SessionID, p.KeyID, p.Channels = uuid.UUID{}, uuid.NewV7(), []uuid.UUID{bobs.ID}
	limited, err := h.Channels.Channels(identity.WithPrincipal(t.Context(), p), []uuid.UUID{open.ID, bobs.ID})
	if err != nil || len(limited) != 1 || limited[0].ID != bobs.ID {
		t.Errorf("a key limited to bobs-room: %+v, %v", limited, err)
	}
}

func TestChannelsTakeOneToAHundredIDs(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	for _, n := range []int{0, channels.MaxChannelLookup + 1} {
		ids := make([]uuid.UUID, n)
		for i := range ids {
			ids[i] = uuid.NewV7()
		}
		if _, err := h.Channels.Channels(ada, ids); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%d ids: %v, want chat.ErrInvalidInput", n, err)
		}
	}
}
