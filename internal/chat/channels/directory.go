// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// DirectorySort is an order of the channel directory.
type DirectorySort string

// The orders of the channel directory: by name, newest first, most members
// first.
const (
	SortByName    DirectorySort = "name"
	SortNewest    DirectorySort = "newest"
	SortByMembers DirectorySort = "members"
)

// DirectoryType is which kind of channel a listing holds.
type DirectoryType string

// The channels a listing holds: the open public and private ones, the open
// public ones, the open private ones, or the archived ones of both kinds.
const (
	TypeAll      DirectoryType = "all"
	TypePublic   DirectoryType = "public"
	TypePrivate  DirectoryType = "private"
	TypeArchived DirectoryType = "archived"
)

// DirectoryShow is whether a listing holds the channels the caller is in.
type DirectoryShow string

// The channels a listing holds by membership: all, those the caller is a
// member of, or those the caller is not in.
const (
	ShowAll       DirectoryShow = "all"
	ShowJoined    DirectoryShow = "joined"
	ShowNotJoined DirectoryShow = "notJoined"
)

// maxDirectoryText is the longest text the directory is searched for, as
// long as a name.
const maxDirectoryText = 80

// DirectoryQuery asks for a page of the channel directory: the channels
// whose name or topic contains Text (all when empty), of Type, as Show
// picks by membership, with Label when it is not zero, in Sort's order,
// after Cursor (the Next of the page before; empty for the first).
type DirectoryQuery struct {
	Text   string
	Sort   DirectorySort
	Type   DirectoryType
	Show   DirectoryShow
	Label  uuid.UUID
	Cursor string
	Limit  int
}

// DirectoryKey is a channel's place in an order of the directory: what a
// cursor carries (EncodeKey in reads.go). Only the parts of the order are used: the
// name, or the id (newest first), or the member count and the name.
type DirectoryKey struct {
	Name    string
	Members int
	ID      uuid.UUID
}

// DirectoryListing is a DirectoryQuery as the store answers it: for Caller,
// whose role each channel carries and whose private channels it holds,
// within Reach when it is not nil (a key limited to channels), behind After
// when it is not nil.
type DirectoryListing struct {
	Text   string
	Sort   DirectorySort
	Type   DirectoryType
	Show   DirectoryShow
	Label  uuid.UUID
	After  *DirectoryKey
	Limit  int
	Caller uuid.UUID
	Reach  []uuid.UUID
	// PublicReads is false for a guest, who reads no public channel it is
	// not in and gets only the channels it is in (docs/explanation/guests.md).
	PublicReads bool
}

// DirectoryPage is one page of the directory and the cursor of the next,
// empty after the last.
type DirectoryPage struct {
	Items []ListedChannel
	Next  string
}

// ListedChannel is a channel in the directory: with the caller's role,
// empty when not a member, and how many are members.
type ListedChannel struct {
	chat.ChannelView
	Members int
}

// Directory lists the channels to browse: the public ones and the private
// ones the caller is a member of, open or archived, joined or not,
// searched by name or topic, sorted, a page at a time. A private channel
// the caller is not in is never listed.
func (s *Service) Directory(ctx context.Context, q DirectoryQuery) (DirectoryPage, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return DirectoryPage{}, err
	}
	l, err := directoryListing(q)
	if err != nil {
		return DirectoryPage{}, err
	}
	limit := paging.Limit(q.Limit)
	l.Limit, l.Caller, l.Reach, l.PublicReads = limit+1, p.UserID, p.Channels, p.ReadsPublic()
	channels, err := s.store.Directory(ctx, l)
	if err != nil {
		return DirectoryPage{}, err
	}
	if len(channels) <= limit {
		return DirectoryPage{Items: channels}, nil
	}
	last := channels[limit-1]
	return DirectoryPage{Items: channels[:limit], Next: chat.EncodeKey(l.choice(), last.Name, strconv.Itoa(last.Members), last.ID.String())}, nil
}

// choice names the order and the channels a cursor is made for.
func (l DirectoryListing) choice() string {
	choice := string(l.Sort) + "/" + string(l.Type) + "/" + string(l.Show)
	if l.Label != (uuid.UUID{}) {
		choice += "/" + l.Label.String()
	}
	return choice
}

// directoryChoices checks the order and which channels a query asks for,
// and fills in the defaults: by name, the open ones, joined or not.
func directoryChoices(q DirectoryQuery) (DirectoryListing, error) {
	l := DirectoryListing{Sort: cmp.Or(q.Sort, SortByName), Type: cmp.Or(q.Type, TypeAll), Show: cmp.Or(q.Show, ShowAll), Label: q.Label}
	switch {
	case !slices.Contains([]DirectorySort{SortByName, SortNewest, SortByMembers}, l.Sort):
		return l, fmt.Errorf("%w: sort: one of name, newest, members", chat.ErrInvalidInput)
	case !slices.Contains([]DirectoryType{TypeAll, TypePublic, TypePrivate, TypeArchived}, l.Type):
		return l, fmt.Errorf("%w: type: one of all, public, private, archived", chat.ErrInvalidInput)
	case !slices.Contains([]DirectoryShow{ShowAll, ShowJoined, ShowNotJoined}, l.Show):
		return l, fmt.Errorf("%w: show: one of all, joined, notJoined", chat.ErrInvalidInput)
	}
	return l, nil
}

// directoryListing checks a query and reads its cursor, which must have
// been made for the same order and the same channels.
func directoryListing(q DirectoryQuery) (DirectoryListing, error) {
	l, err := directoryChoices(q)
	if err != nil {
		return l, err
	}
	l.Text = strings.TrimSpace(q.Text)
	if utf8.RuneCountInString(l.Text) > maxDirectoryText || !chat.PlainText(l.Text) {
		return l, fmt.Errorf("%w: q: at most %d characters", chat.ErrInvalidInput, maxDirectoryText)
	}
	if q.Cursor == "" {
		return l, nil
	}
	parts, err := chat.DecodeKey(q.Cursor, 4)
	if err != nil {
		return l, err
	}
	members, mErr := strconv.Atoi(parts[2])
	id, idErr := uuid.Parse(parts[3])
	if parts[0] != l.choice() || !chat.ChannelNamed(parts[1]) || mErr != nil || members < 0 || idErr != nil {
		return l, paging.InvalidCursor(chat.ErrInvalidInput)
	}
	l.After = &DirectoryKey{Name: parts[1], Members: members, ID: id}
	return l, nil
}
