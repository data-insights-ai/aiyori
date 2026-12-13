// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"maps"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/presence"
)

// The shutdown hook holds the components' stop until Run ended the
// connections, and gives up when its own deadline passes.
func TestAwaitDrainWaitsForTheConnectionsToEnd(t *testing.T) {
	t.Parallel()
	rt := testRealtime(t)
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	rt.AwaitDrain(ended) // not drained: returns with its context

	waited := make(chan struct{})
	go func() {
		rt.AwaitDrain(t.Context())
		close(waited)
	}()
	select {
	case <-waited:
		t.Fatal("returned before the drain ended")
	default:
	}
	close(rt.drained)
	<-waited
}

// watchedPeople is whom connection id's list names, and what of each.
func watchedPeople(rt *Server, id string) map[uuid.UUID]presence.Grant {
	rt.watching.mu.Lock()
	defer rt.watching.mu.Unlock()
	n := rt.watching.byConn[id]
	if n == nil {
		return nil
	}
	return maps.Clone(n.grants)
}

// A token refresh reads a list's grants again and puts them in its place.
func TestARegrantReplacesTheListItRead(t *testing.T) {
	t.Parallel()
	rt := testRealtime(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	adas := &fakeConn{id: "ada-1"}
	rt.watching.connected(adas.ID())
	rt.watching.set(adas, ada, []presence.Grant{{UserID: bob, Presence: true}})
	rt.regrantList(t.Context(), adas.ID(), func(_ context.Context, viewer uuid.UUID, people []uuid.UUID) ([]presence.Grant, error) {
		if viewer != ada || !slices.Equal(people, []uuid.UUID{bob}) {
			t.Errorf("regrant read %v of %v", people, viewer)
		}
		return []presence.Grant{{UserID: bob}}, nil // no longer sharing a conversation
	})
	if g := watchedPeople(rt, adas.ID()); len(g) != 1 || g[bob].Presence {
		t.Errorf("after the regrant ada watches %+v, want bob without presence", g)
	}
}

// A list the browser names while a regrant reads the old one's grants
// wins: the regrant's grants, read for the old list, are dropped.
func TestAWatchListNamedDuringARegrantWins(t *testing.T) {
	t.Parallel()
	rt := testRealtime(t)
	ada, bob, carla := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	adas := &fakeConn{id: "ada-1"}
	rt.watching.connected(adas.ID())
	rt.watching.set(adas, ada, []presence.Grant{{UserID: bob, Presence: true}})
	rt.regrantList(t.Context(), adas.ID(), func(context.Context, uuid.UUID, []uuid.UUID) ([]presence.Grant, error) {
		// The PUT lands while the regrant waits for the database.
		rt.watching.set(adas, ada, []presence.Grant{{UserID: carla, Presence: true}})
		return []presence.Grant{{UserID: bob, Presence: true}}, nil
	})
	if g := watchedPeople(rt, adas.ID()); len(g) != 1 || !g[carla].Presence {
		t.Errorf("ada watches %+v, want carla, the list she named last", g)
	}
}

// A connection that ends while a regrant reads keeps no list, and one that
// ended takes none: nothing is left for a connection nobody holds.
func TestAConnectionThatEndsKeepsNoWatchList(t *testing.T) {
	t.Parallel()
	rt := testRealtime(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	adas := &fakeConn{id: "ada-1"}
	rt.watching.connected(adas.ID())
	rt.watching.set(adas, ada, []presence.Grant{{UserID: bob, Presence: true}})
	rt.regrantList(t.Context(), adas.ID(), func(context.Context, uuid.UUID, []uuid.UUID) ([]presence.Grant, error) {
		rt.watching.forget(adas.ID()) // the disconnect, during the read
		return []presence.Grant{{UserID: bob, Presence: true}}, nil
	})
	if g := watchedPeople(rt, adas.ID()); g != nil {
		t.Errorf("an ended connection keeps the list %+v", g)
	}
	// A watch that was on its way when the connection ended.
	if rt.watching.set(adas, ada, []presence.Grant{{UserID: bob, Presence: true}}) || watchedPeople(rt, adas.ID()) != nil {
		t.Error("an ended connection took a new list")
	}
	rt.watching.mu.Lock()
	defer rt.watching.mu.Unlock()
	if len(rt.watching.byPerson) != 0 || len(rt.watching.open) != 0 {
		t.Errorf("left behind: %d people, %d open", len(rt.watching.byPerson), len(rt.watching.open))
	}
}
