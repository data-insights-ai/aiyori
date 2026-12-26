// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package people_test

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
)

// A guest sees and brings in only the people it shares a channel with
// (docs/explanation/guests.md); everyone else sees everyone.
func TestAGuestSeesOnlyItsCoMembers(t *testing.T) {
	readable := identitytest.Readable{}
	h := newHarness(t, identity.WithChannels(readable))
	ada := h.Admin()
	channel := uuid.New()
	readable[channel] = []uuid.UUID{ada.User.ID}
	gus := h.Guest(ada.Token, 30, channel)
	bob := h.Member()
	readable[channel] = append(readable[channel], gus.User.ID)
	as := h.As(gus.Token)

	names := func(people []identity.Person) []string {
		var out []string
		for _, p := range people {
			out = append(out, p.DisplayName)
		}
		slices.Sort(out)
		return out
	}
	if dir, err := h.People.Directory(as); err != nil || !slices.Equal(names(dir), []string{"Ada Admin", "Gus Guest"}) {
		t.Errorf("directory %v, %v", names(dir), err)
	}
	if found, err := h.People.SearchDirectory(as, "Bob", 10); err != nil || len(found) != 0 {
		t.Errorf("search %v, %v", names(found), err)
	}
	if entries, err := h.People.DirectoryEntries(as, []uuid.UUID{bob.User.ID, ada.User.ID}); err != nil || !slices.Equal(names(entries), []string{"Ada Admin"}) {
		t.Errorf("entries %v, %v", names(entries), err)
	}
	if _, err := h.People.Profile(as, bob.User.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("profile of a stranger: %v", err)
	}
	if err := h.Service.Addable(as, []uuid.UUID{bob.User.ID}); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("a guest brings in a stranger: %v", err)
	}
	if err := h.Service.Addable(as, []uuid.UUID{ada.User.ID}); err != nil {
		t.Errorf("a guest brings in a co-member: %v", err)
	}
	if known, err := h.People.Names(as); err != nil || slices.Contains(known, bob.User.DisplayName) {
		t.Errorf("a guest learns the names %v, %v", known, err)
	}
	if dir, err := h.People.Directory(h.As(bob.Token)); err != nil || len(dir) != 3 {
		t.Errorf("a member's directory %v, %v", names(dir), err)
	}
	if guests, err := h.Service.Guests(t.Context(), []uuid.UUID{gus.User.ID, bob.User.ID}); err != nil || !slices.Equal(guests, []uuid.UUID{gus.User.ID}) {
		t.Errorf("guests %v, %v", guests, err)
	}
	if in, err := h.Service.InsidersOf(t.Context(), []uuid.UUID{gus.User.ID, bob.User.ID}); err != nil || !slices.Equal(in, []uuid.UUID{bob.User.ID}) {
		t.Errorf("insiders %v, %v", in, err)
	}
}
