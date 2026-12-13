// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sidebar

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// SectionKind is what a section of the sidebar holds.
type SectionKind string

// The kinds of section. Favorites, channels and direct are there once
// each; a conversation in favorites or in a person's own section is
// listed there only, the others under channels or direct.
const (
	SectionFavorites SectionKind = "favorites"
	SectionChannels  SectionKind = "channels"
	SectionDirect    SectionKind = "direct"
	SectionCustom    SectionKind = "custom"
)

// SectionSort is the order of a section's conversations.
type SectionSort string

// The orders: newest activity first, by name, or unread ones first and
// then by name.
const (
	SortRecent       SectionSort = "recent"
	SortAlphabetical SectionSort = "alphabetical"
	SortUnread       SectionSort = "unread"
)

// Section is one section of a person's sidebar.
type Section struct {
	// ID names a custom section; the other kinds have none.
	ID        uuid.UUID
	Kind      SectionKind
	Name      string // a custom section's, empty for the others
	Collapsed bool
	Sort      SectionSort
	// ChannelIDs are the conversations placed in favorites or a custom
	// section; channels and direct list what is placed nowhere else.
	ChannelIDs []uuid.UUID
}

// Sidebar is how a person arranged their conversations: the sections in
// order. It follows the person to every device.
type Sidebar struct {
	UserID   uuid.UUID
	Sections []Section
	// UpdatedAt is the version a change names; zero for the default
	// sidebar of a person who never changed it.
	UpdatedAt time.Time
}

const (
	maxCustomSections = 20
	maxSectionName    = 80
	maxPlaced         = 500
)

// DefaultSections is the sidebar of a person who never changed it:
// favorites, channels, then direct conversations, by name.
func DefaultSections() []Section {
	return []Section{
		{Kind: SectionFavorites, Sort: SortAlphabetical, ChannelIDs: []uuid.UUID{}},
		{Kind: SectionChannels, Sort: SortAlphabetical, ChannelIDs: []uuid.UUID{}},
		{Kind: SectionDirect, Sort: SortAlphabetical, ChannelIDs: []uuid.UUID{}},
	}
}

// MySidebar is the caller's sidebar, the default one before they changed
// it. Conversations they are no longer in are left out.
func (s *Service) MySidebar(ctx context.Context) (Sidebar, error) {
	p, err := sidebarCaller(ctx)
	if err != nil {
		return Sidebar{}, err
	}
	sb, err := s.store.Sidebar(ctx, p.UserID)
	if errors.Is(err, chat.ErrNotFound) {
		return Sidebar{UserID: p.UserID, Sections: DefaultSections()}, nil
	}
	if err != nil {
		return Sidebar{}, err
	}
	sb.Sections, err = s.onlyMine(ctx, s.store, p.UserID, sb.Sections)
	return sb, err
}

// SetMySidebar replaces the caller's sidebar of version was (nil for the
// default one): a change made on another version is ErrConflict, so one
// made on another device at the same time is not lost; the client reads
// the sidebar again and makes its change on that. A custom section
// without an id gets one; conversations the caller is not in are
// dropped, so a layout sent from a device that has not heard of a leave
// still applies. The caller's other devices hear sidebar.changed.
func (s *Service) SetMySidebar(ctx context.Context, sections []Section, was *time.Time) (Sidebar, error) {
	p, err := sidebarCaller(ctx)
	if err != nil {
		return Sidebar{}, err
	}
	sections, err = normalizeSections(sections)
	if err != nil {
		return Sidebar{}, err
	}
	sb := Sidebar{UserID: p.UserID, UpdatedAt: nextVersion(s.k.Now(), was)}
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		if sb.Sections, err = s.onlyMine(ctx, tx, p.UserID, sections); err != nil {
			return err
		}
		stored, err := tx.SetSidebar(ctx, sb, was)
		if err != nil {
			return err
		}
		if !stored {
			return fmt.Errorf("%w: updatedAt: the sidebar changed since; read it again", chat.ErrConflict)
		}
		events.Add(chat.Event{Type: chat.SidebarChanged, Topic: chat.UserTopic(p.UserID)})
		return nil
	})
	if err != nil {
		return Sidebar{}, err
	}
	return sb, nil
}

// nextVersion is the version a change stores: now as the database keeps
// it, in microseconds, and always after was, so two changes in one
// microsecond still differ.
func nextVersion(now time.Time, was *time.Time) time.Time {
	at := now.Truncate(time.Microsecond)
	if was != nil && !at.After(*was) {
		at = was.Add(time.Microsecond)
	}
	return at
}

// sidebarCaller is the caller of a sidebar operation. A key limited to
// channels has none: the sidebar names conversations outside its list.
func sidebarCaller(ctx context.Context) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return p, err
	}
	if p.Limited() {
		return p, chat.ErrForbidden
	}
	return p, nil
}

// onlyMine keeps in each section the conversations the person is in.
func (s *Service) onlyMine(ctx context.Context, store Store, userID uuid.UUID, sections []Section) ([]Section, error) {
	var placed []uuid.UUID
	for _, sec := range sections {
		placed = append(placed, sec.ChannelIDs...)
	}
	if len(placed) == 0 {
		return sections, nil
	}
	mine, err := store.MemberChannelsAmong(ctx, userID, placed)
	if err != nil {
		return nil, fmt.Errorf("sidebar channels: %w", err)
	}
	out := slices.Clone(sections)
	for i := range out {
		out[i].ChannelIDs = slices.DeleteFunc(slices.Clone(out[i].ChannelIDs), func(id uuid.UUID) bool {
			return !slices.Contains(mine, id)
		})
	}
	return out, nil
}

// normalizeSections checks a sidebar: favorites, channels and direct once
// each, up to 20 custom sections with a name, a known order, and each
// conversation placed once at most, in favorites or a custom section.
func normalizeSections(in []Section) ([]Section, error) {
	if len(in) > maxCustomSections+3 {
		return nil, fmt.Errorf("%w: sections: up to %d of one's own", chat.ErrInvalidInput, maxCustomSections)
	}
	seen := map[SectionKind]bool{}
	placed := map[uuid.UUID]bool{}
	ids := map[uuid.UUID]bool{}
	out := make([]Section, len(in))
	for i, sec := range in {
		sec, err := normalizeSection(sec, seen, ids)
		if err != nil {
			return nil, fmt.Errorf("sections[%d]: %w", i, err)
		}
		for _, id := range sec.ChannelIDs {
			if placed[id] {
				return nil, fmt.Errorf("%w: sections[%d]: channel %s is placed twice", chat.ErrInvalidInput, i, id)
			}
			placed[id] = true
		}
		out[i] = sec
	}
	if !seen[SectionFavorites] || !seen[SectionChannels] || !seen[SectionDirect] {
		return nil, fmt.Errorf("%w: sections: favorites, channels and direct are each there once", chat.ErrInvalidInput)
	}
	if len(placed) > maxPlaced {
		return nil, fmt.Errorf("%w: sections: up to %d conversations placed", chat.ErrInvalidInput, maxPlaced)
	}
	return out, nil
}

// normalizeSection checks one section, given the kinds and custom ids
// seen before it, and gives a new custom section its id.
func normalizeSection(sec Section, seen map[SectionKind]bool, ids map[uuid.UUID]bool) (Section, error) {
	if !slices.Contains([]SectionSort{SortRecent, SortAlphabetical, SortUnread}, sec.Sort) {
		return sec, fmt.Errorf("%w: sort: recent, alphabetical or unread", chat.ErrInvalidInput)
	}
	if sec.ChannelIDs == nil {
		sec.ChannelIDs = []uuid.UUID{}
	}
	if sec.Kind != SectionCustom {
		return builtInSection(sec, seen)
	}
	sec.Name = strings.TrimSpace(sec.Name)
	if sec.Name == "" || utf8.RuneCountInString(sec.Name) > maxSectionName || strings.ContainsFunc(sec.Name, chat.Invisible) {
		return sec, fmt.Errorf("%w: name: 1 to %d characters on one line", chat.ErrInvalidInput, maxSectionName)
	}
	if sec.ID == (uuid.UUID{}) {
		sec.ID = uuid.NewV7()
	}
	if ids[sec.ID] {
		return sec, fmt.Errorf("%w: id: twice", chat.ErrInvalidInput)
	}
	ids[sec.ID] = true
	return sec, nil
}

// builtInSection checks favorites, channels or direct: there once, with
// no id or name, and only favorites places conversations.
func builtInSection(sec Section, seen map[SectionKind]bool) (Section, error) {
	if !slices.Contains([]SectionKind{SectionFavorites, SectionChannels, SectionDirect}, sec.Kind) {
		return sec, fmt.Errorf("%w: kind: favorites, channels, direct or custom", chat.ErrInvalidInput)
	}
	if seen[sec.Kind] {
		return sec, fmt.Errorf("%w: kind: %s is there once", chat.ErrInvalidInput, sec.Kind)
	}
	seen[sec.Kind] = true
	if sec.ID != (uuid.UUID{}) || sec.Name != "" {
		return sec, fmt.Errorf("%w: only a custom section has an id and a name", chat.ErrInvalidInput)
	}
	if sec.Kind != SectionFavorites && len(sec.ChannelIDs) > 0 {
		return sec, fmt.Errorf("%w: channelIds: %s lists what is placed nowhere else", chat.ErrInvalidInput, sec.Kind)
	}
	return sec, nil
}
