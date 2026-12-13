// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/organizing"
	"github.com/data-insights-ai/aiyori/internal/chat/sidebar"
)

// organizingCases are what an organizing.Store holds of pins and saved
// messages.
var organizingCases = cases{
	{"a message is pinned once, listed last pinned first and unpinned", pins},
	{"a message is saved once per person, listed newest save first and forgotten", saves},
}

func pins(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	first, second, gone := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 3), post(t, s, c.ID, ada, uuid.UUID{}, 4)
	pin := func(m chat.Message, minute int) bool {
		t.Helper()
		return must(s.InsertPin(ctx, organizing.Pin{Message: m, PinnedBy: ada, PinnedAt: at(minute)}))(t)
	}
	if !pin(first, 5) || pin(first, 6) {
		t.Error("a message is pinned once")
	}
	pin(second, 7)
	pin(gone, 8)
	if err := s.MarkDeleted(ctx, gone.ID, at(9)); err != nil {
		t.Fatal(err)
	}
	if n := must(s.CountPins(ctx, c.ID))(t); n != 3 {
		t.Errorf("pins counted: %d", n)
	}
	got := must(s.Pins(ctx, c.ID, 10))(t)
	if len(got) != 2 || got[0].Message.ID != second.ID || got[1].Message.ID != first.ID || got[1].PinnedBy != ada || !got[1].PinnedAt.Equal(at(5)) {
		t.Errorf("pins, last pinned first, without the deleted message: %+v", got)
	}
	if got := must(s.Pins(ctx, c.ID, 1))(t); len(got) != 1 || got[0].Message.ID != second.ID {
		t.Errorf("the last pin: %+v", got)
	}
	if removed, err := s.DeletePin(ctx, first.ID); err != nil || !removed {
		t.Errorf("unpinned: %v, %v", removed, err)
	}
	if removed, err := s.DeletePin(ctx, first.ID); err != nil || removed {
		t.Errorf("unpinned again: %v, %v", removed, err)
	}
}

func saves(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	first, second, gone := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 3), post(t, s, c.ID, ada, uuid.UUID{}, 4)
	save := func(user uuid.UUID, m chat.Message, minute int) (organizing.Saved, bool) {
		t.Helper()
		saved := organizing.Saved{ID: uuid.NewV7(), UserID: user, Message: m, SavedAt: at(minute)}
		return saved, must(s.InsertSaved(ctx, saved))(t)
	}
	if _, ok := save(bob, first, 5); !ok {
		t.Error("saved")
	}
	if _, ok := save(bob, first, 6); ok {
		t.Error("saved twice")
	}
	last, _ := save(bob, second, 7)
	save(bob, gone, 8)
	save(ada, first, 9)
	if err := s.MarkDeleted(ctx, gone.ID, at(10)); err != nil {
		t.Fatal(err)
	}
	got := must(s.SavedOf(ctx, bob, uuid.Max(), 10))(t)
	if len(got) != 2 || got[0].Message.ID != second.ID || got[1].Message.ID != first.ID || !got[1].SavedAt.Equal(at(5)) {
		t.Errorf("bob's saves, newest first, without the deleted message: %+v", got)
	}
	if got := must(s.SavedOf(ctx, bob, last.ID, 10))(t); len(got) != 1 || got[0].Message.ID != first.ID {
		t.Errorf("older than the last save: %+v", got)
	}
	if among := must(s.SavedAmong(ctx, bob, []uuid.UUID{first.ID, second.ID, uuid.NewV7()}))(t); !sameSet(among, []uuid.UUID{first.ID, second.ID}) {
		t.Errorf("saved among: %v", among)
	}
	if removed, err := s.DeleteSaved(ctx, bob, first.ID); err != nil || !removed {
		t.Errorf("forgotten: %v, %v", removed, err)
	}
	if removed, err := s.DeleteSaved(ctx, bob, first.ID); err != nil || removed {
		t.Errorf("forgotten again: %v, %v", removed, err)
	}
	if among := must(s.SavedAmong(ctx, ada, []uuid.UUID{first.ID}))(t); !slices.Equal(among, []uuid.UUID{first.ID}) {
		t.Errorf("ada's save stays: %v", among)
	}
}

// sidebarCases are what a sidebar.Store holds of a person's sidebar.
var sidebarCases = cases{
	{"a sidebar is stored first, then only in place of the version read", sidebars},
}

func sidebars(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c, other := channel(t, s, chat.KindPublic, "general", ada, 1), channel(t, s, chat.KindPublic, "other", uuid.NewV7(), 1)
	if _, err := s.Sidebar(ctx, ada); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("before the first change: %v", err)
	}
	first := sidebar.Sidebar{UserID: ada, UpdatedAt: at(2), Sections: []sidebar.Section{
		{Kind: sidebar.SectionFavorites, Sort: sidebar.SortRecent, ChannelIDs: []uuid.UUID{c.ID}},
		{ID: uuid.NewV7(), Kind: sidebar.SectionCustom, Name: "Projects", Collapsed: true, Sort: sidebar.SortAlphabetical, ChannelIDs: []uuid.UUID{}},
		{Kind: sidebar.SectionChannels, Sort: sidebar.SortUnread, ChannelIDs: []uuid.UUID{}},
	}}
	if stored, err := s.SetSidebar(ctx, first, nil); err != nil || !stored {
		t.Fatalf("the first: %v, %v", stored, err)
	}
	if stored, err := s.SetSidebar(ctx, first, nil); err != nil || stored {
		t.Errorf("a first again: %v, %v", stored, err)
	}
	got := must(s.Sidebar(ctx, ada))(t)
	got.UpdatedAt = got.UpdatedAt.UTC()
	if !reflect.DeepEqual(got, first) {
		t.Errorf("read back:\n%+v\nwant\n%+v", got, first)
	}
	second := first
	second.UpdatedAt, second.Sections = at(3), first.Sections[:1]
	stale := at(1)
	if stored, err := s.SetSidebar(ctx, second, &stale); err != nil || stored {
		t.Errorf("in place of another version: %v, %v", stored, err)
	}
	was := at(2)
	if stored, err := s.SetSidebar(ctx, second, &was); err != nil || !stored {
		t.Errorf("in place of the one read: %v, %v", stored, err)
	}
	if got := must(s.Sidebar(ctx, ada))(t); len(got.Sections) != 1 || !got.UpdatedAt.Equal(at(3)) {
		t.Errorf("the second: %+v", got)
	}
	if among := must(s.MemberChannelsAmong(ctx, ada, []uuid.UUID{c.ID, other.ID, uuid.NewV7()}))(t); !reflect.DeepEqual(among, []uuid.UUID{c.ID}) {
		t.Errorf("ada's channels among: %v", among)
	}
}
