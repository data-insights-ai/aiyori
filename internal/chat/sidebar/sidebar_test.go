// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sidebar_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/sidebar"
)

func TestASidebarStartsAsTheDefaultAndFollowsThePerson(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	plans := h.Channel(ada, "plans", chat.KindPublic)

	sb, err := h.service.MySidebar(ada)
	if err != nil || !slices.EqualFunc(sb.Sections, sidebar.DefaultSections(), sameSection) {
		t.Fatalf("a new person's sidebar = %+v, %v", sb, err)
	}
	sections := sidebar.DefaultSections()
	sections[0].ChannelIDs = []uuid.UUID{plans.ID}
	sections[2].Collapsed, sections[2].Sort = true, sidebar.SortUnread
	work := sidebar.Section{Kind: sidebar.SectionCustom, Name: " Work ", Sort: sidebar.SortRecent, ChannelIDs: []uuid.UUID{general.ID}}
	sections = slices.Insert(sections, 1, work)
	set, err := h.service.SetMySidebar(ada, sections, nil)
	if err != nil {
		t.Fatal(err)
	}
	if set.Sections[1].ID == (uuid.UUID{}) || set.Sections[1].Name != "Work" {
		t.Errorf("a new section = %+v, want an id and its name trimmed", set.Sections[1])
	}
	got, _ := h.service.MySidebar(ada)
	if !slices.EqualFunc(got.Sections, set.Sections, sameSection) {
		t.Errorf("read back %+v, want %+v", got.Sections, set.Sections)
	}
	if e := h.Store.Events(); e[len(e)-1].Type != chat.SidebarChanged || e[len(e)-1].Topic != chat.UserTopic(adaID) {
		t.Errorf("last event %+v, want sidebar.changed to the person", e[len(e)-1])
	}
	// Sent again with its id, the section stays the same one.
	if again, _ := h.service.SetMySidebar(ada, set.Sections, &set.UpdatedAt); again.Sections[1].ID != set.Sections[1].ID {
		t.Errorf("the section's id changed to %s", again.Sections[1].ID)
	}
}

func TestASidebarListsOnlyTheConversationsOneIsIn(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	shared := h.Channel(ada, "shared", chat.KindPublic)
	adas := h.Channel(ada, "adas", chat.KindPrivate)
	if _, err := h.Channels.AddMember(ada, shared.ID, bobID); err != nil {
		t.Fatal(err)
	}
	sections := sidebar.DefaultSections()
	sections[0].ChannelIDs = []uuid.UUID{adas.ID, shared.ID, uuid.NewV7()}
	set, err := h.service.SetMySidebar(bob, sections, nil)
	if err != nil || !slices.Equal(set.Sections[0].ChannelIDs, []uuid.UUID{shared.ID}) {
		t.Fatalf("set %+v, %v: want only the channel bob is in", set.Sections[0], err)
	}
	if err := h.Channels.RemoveMember(bob, shared.ID, bobID); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.service.MySidebar(bob); len(got.Sections[0].ChannelIDs) != 0 {
		t.Errorf("after leaving, favorites hold %v", got.Sections[0].ChannelIDs)
	}
}

func TestASidebarIsCheckedWhole(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "c", chat.KindPublic)
	custom := func(name string) sidebar.Section {
		return sidebar.Section{Kind: sidebar.SectionCustom, Name: name, Sort: sidebar.SortAlphabetical}
	}
	with := func(change func([]sidebar.Section) []sidebar.Section) []sidebar.Section {
		return change(sidebar.DefaultSections())
	}
	for name, sections := range map[string][]sidebar.Section{
		"no favorites":   sidebar.DefaultSections()[1:],
		"two channels":   append(sidebar.DefaultSections(), sidebar.Section{Kind: sidebar.SectionChannels, Sort: sidebar.SortRecent}),
		"unknown kind":   append(sidebar.DefaultSections(), sidebar.Section{Kind: "pinned", Sort: sidebar.SortRecent}),
		"unknown sort":   with(func(s []sidebar.Section) []sidebar.Section { s[0].Sort = "manual"; return s }),
		"no name":        append(sidebar.DefaultSections(), custom("  ")),
		"long name":      append(sidebar.DefaultSections(), custom(strings.Repeat("a", 81))),
		"two lines":      append(sidebar.DefaultSections(), custom("a\nb")),
		"named channels": with(func(s []sidebar.Section) []sidebar.Section { s[1].Name = "x"; return s }),
		"placed under channels": with(func(s []sidebar.Section) []sidebar.Section {
			s[1].ChannelIDs = []uuid.UUID{c.ID}
			return s
		}),
		"placed twice": with(func(s []sidebar.Section) []sidebar.Section {
			s[0].ChannelIDs = []uuid.UUID{c.ID}
			x := custom("x")
			x.ChannelIDs = []uuid.UUID{c.ID}
			return append(s, x)
		}),
		"same id twice": with(func(s []sidebar.Section) []sidebar.Section {
			x, y := custom("x"), custom("y")
			x.ID, y.ID = c.ID, c.ID
			return append(s, x, y)
		}),
		"too many": with(func(s []sidebar.Section) []sidebar.Section {
			for range 21 {
				s = append(s, custom("x"))
			}
			return s
		}),
	} {
		if _, err := h.service.SetMySidebar(ada, sections, nil); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s: %v, want chat.ErrInvalidInput", name, err)
		}
	}
}

func TestAChangeMadeOnAnotherVersionIsAConflict(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	first, err := h.service.SetMySidebar(ada, sidebar.DefaultSections(), nil)
	if err != nil {
		t.Fatal(err)
	}
	// Another device that read the default sidebar, and one that read the
	// first version, both change it after the first change.
	if _, err := h.service.SetMySidebar(ada, sidebar.DefaultSections(), nil); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a change of the default after the first: %v, want chat.ErrConflict", err)
	}
	// Two changes within one microsecond are still two versions.
	second, err := h.service.SetMySidebar(ada, first.Sections, &first.UpdatedAt)
	if err != nil || !second.UpdatedAt.After(first.UpdatedAt) {
		t.Fatalf("second = %v, %v: want a later version", second.UpdatedAt, err)
	}
	if _, err := h.service.SetMySidebar(ada, first.Sections, &first.UpdatedAt); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a change of the first version after the second: %v, want chat.ErrConflict", err)
	}
	if got, _ := h.service.MySidebar(ada); !got.UpdatedAt.Equal(second.UpdatedAt) {
		t.Errorf("read %v, want the second version", got.UpdatedAt)
	}
	sidebarEvents := 0
	for _, e := range h.Store.Events() {
		if e.Type == chat.SidebarChanged && e.Topic == chat.UserTopic(adaID) {
			sidebarEvents++
		}
	}
	if sidebarEvents != 2 {
		t.Errorf("%d sidebar.changed, want one per stored change", sidebarEvents)
	}
}

func TestAKeyLimitedToChannelsHasNoSidebar(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "c", chat.KindPublic)
	key := chattest.LimitedKey(ada, c.ID)
	if _, err := h.service.MySidebar(key); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("read: %v, want chat.ErrForbidden", err)
	}
	if _, err := h.service.SetMySidebar(key, sidebar.DefaultSections(), nil); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("set: %v, want chat.ErrForbidden", err)
	}
}

func sameSection(a, b sidebar.Section) bool {
	return a.ID == b.ID && a.Kind == b.Kind && a.Name == b.Name && a.Collapsed == b.Collapsed &&
		a.Sort == b.Sort && slices.Equal(a.ChannelIDs, b.ChannelIDs)
}
