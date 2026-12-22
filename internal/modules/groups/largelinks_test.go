// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package groups_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
)

// large is a world with a group of more people than one transaction adds,
// and an unlinked channel of Ada's.
func large(t *testing.T) (w *linkedWorld, g groups.Group, people []uuid.UUID, channelID uuid.UUID) {
	t.Helper()
	w = newLinkedWorld(t)
	for range 2*channels.AtOnce + 5 {
		_, id := w.chat.Member()
		w.people.Enable(id)
		people = append(people, id)
	}
	g, err := w.service.Create(w.ada, groups.New{Handle: "all", DisplayName: "All", Members: people})
	if err != nil {
		t.Fatal(err)
	}
	return w, g, people, w.chat.Channel(w.ada, "all", chat.KindPrivate).ID
}

// heard follows the member events written since from, as the module hears
// them, and returns how many there are now.
func (w *linkedWorld) heard(t *testing.T, from int) int {
	t.Helper()
	events := w.store.MemberEvents()
	for _, e := range events[from:] {
		// At least once: a job that ran and was lost runs again.
		for range 2 {
			if err := w.service.Follow(context.Background(), e.Group, e.User); err != nil {
				t.Fatal(err)
			}
		}
	}
	return len(events)
}

// in are those of people in the channel.
func (w *linkedWorld) in(t *testing.T, channelID uuid.UUID, people []uuid.UUID) []uuid.UUID {
	t.Helper()
	ids, err := w.chat.Service.MemberIDs(t.Context(), channelID)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(slices.Clone(people), func(id uuid.UUID) bool { return !slices.Contains(ids, id) })
}

// Linking a large group holds the channel for its first people only, so
// posting there goes on; the module brings the rest one by one. Unlinking
// takes all of them out before it answers: nobody reads on.
func TestALargeGroupJoinsAFewAtATimeAndLeavesAtOnce(t *testing.T) {
	w, g, people, c := large(t)
	done := w.heard(t, 0)
	// Taken out by hand before the link: a new link brings them in again.
	last := people[len(people)-1]
	if _, err := w.chat.Channels.AddMember(w.ada, c, last); err != nil {
		t.Fatal(err)
	}
	if err := w.chat.Channels.RemoveMember(w.ada, c, last); err != nil {
		t.Fatal(err)
	}
	if _, err := w.links.Link(w.ada, c, g.ID, false); err != nil {
		t.Fatal(err)
	}
	if n := len(w.in(t, c, people)); n != channels.AtOnce {
		t.Errorf("%d joined with the link, want the first %d", n, channels.AtOnce)
	}
	done = w.heard(t, done)
	if n := len(w.in(t, c, people)); n != len(people) {
		t.Errorf("%d joined in the end, want all %d", n, len(people))
	}
	// Linking again has nobody left to bring.
	if _, err := w.links.Link(w.ada, c, g.ID, false); err != nil {
		t.Fatal(err)
	}
	if n := len(w.store.MemberEvents()); n != done {
		t.Errorf("%d more to follow after linking again, want none", n-done)
	}
	if err := w.links.Unlink(w.ada, c, g.ID); err != nil {
		t.Fatal(err)
	}
	if left := w.in(t, c, people); len(left) != 0 {
		t.Errorf("%d stayed after the unlink, want none", len(left))
	}
}

// People whose leaving an earlier release left to work it then lost are in
// the channel through a group that is linked there no more: the module
// finds them.
func TestThoseALostUnlinkLeftBehindAreTakenOut(t *testing.T) {
	w, g, people, c := large(t)
	done := w.heard(t, 0)
	if _, err := w.links.Link(w.ada, c, g.ID, false); err != nil {
		t.Fatal(err)
	}
	w.heard(t, done)
	if n, err := w.service.Sweep(t.Context()); err != nil || n != 0 {
		t.Errorf("swept %d with the link there, %v, want none", n, err)
	}
	if _, err := w.chat.Store.UnlinkGroup(t.Context(), c, g.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := w.service.Sweep(t.Context()); err != nil || n != len(people) {
		t.Errorf("swept %d, %v, want %d", n, err, len(people))
	}
	if left := w.in(t, c, people); len(left) != 0 {
		t.Errorf("%d stayed, want none", len(left))
	}
	if n, err := w.service.Sweep(t.Context()); err != nil || n != 0 {
		t.Errorf("swept %d again, %v, want none", n, err)
	}
}

// A deleted group's people leave its channels, however many they are.
func TestALargeDeletedGroupLeavesItsChannels(t *testing.T) {
	w, g, people, c := large(t)
	done := w.heard(t, 0)
	if _, err := w.links.Link(w.ada, c, g.ID, false); err != nil {
		t.Fatal(err)
	}
	done = w.heard(t, done)
	if err := w.service.Delete(w.ada, g.ID); err != nil {
		t.Fatal(err)
	}
	w.heard(t, done)
	if left := w.in(t, c, people); len(left) != 0 {
		t.Errorf("%d stayed after the group was deleted, want none", len(left))
	}
}
