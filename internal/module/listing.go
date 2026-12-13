// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"context"
	"strconv"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// The keyset listing of a person's own items, which the drafts,
// scheduled messages and reminders modules page alike.

// Key is an item's place in its list: the time the list is sorted by (a
// draft's last edit, a message's send time, a reminder's time) and its id.
// A cursor carries it (chat.EncodeKey) with the list it was made for, so
// a page goes on behind the last item even when that item is gone
// meanwhile (a reminder marked done), and a cursor of another list is
// refused rather than read as a place in this one.
type Key struct {
	At time.Time
	ID uuid.UUID
}

// Listing asks the store for a page of a person's items: within Channels
// when it is not nil (a key limited to them, ADR 0009), behind After when
// it is not nil, up to Limit.
type Listing struct {
	UserID   uuid.UUID
	Channels []uuid.UUID
	After    *Key
	Limit    int
}

// KeyPage is one page of a list and the cursor of the next, empty after
// the last.
type KeyPage[T any] struct {
	Items []T
	Next  string
}

// ListingOf reads a page request of the list named `list` for the caller;
// it holds one more than the page, which tells whether another follows. A
// cursor this API did not give for the list is invalid, wrapped.
func ListingOf(ctx context.Context, list, cursor string, limit int, invalid error) (Listing, int, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Listing{}, 0, err
	}
	limit = paging.Limit(limit)
	l := Listing{UserID: p.UserID, Channels: p.Channels, Limit: limit + 1}
	if cursor == "" {
		return l, limit, nil
	}
	parts, err := chat.DecodeKey(cursor, 3)
	if err != nil || parts[0] != list {
		return l, limit, paging.InvalidCursor(invalid)
	}
	nanos, nErr := strconv.ParseInt(parts[1], 10, 64)
	id, idErr := uuid.Parse(parts[2])
	if nErr != nil || idErr != nil {
		return l, limit, paging.InvalidCursor(invalid)
	}
	l.After = &Key{At: time.Unix(0, nanos).UTC(), ID: id}
	return l, limit, nil
}

// KeyPageOf cuts limit+1 listed items of `list` to a page; key places an
// item.
func KeyPageOf[T any](list string, items []T, limit int, key func(T) Key) KeyPage[T] {
	if len(items) <= limit {
		return KeyPage[T]{Items: items}
	}
	last := key(items[limit-1])
	return KeyPage[T]{Items: items[:limit], Next: chat.EncodeKey(list, strconv.FormatInt(last.At.UnixNano(), 10), last.ID.String())}
}

// AnswerPage is a page in the API's types for a list operation's answer:
// each item through to, and the next cursor, nil after the last.
func AnswerPage[T, A any](p KeyPage[T], to func(T) A) ([]A, *string) {
	items := make([]A, len(p.Items))
	for i, item := range p.Items {
		items[i] = to(item)
	}
	if p.Next == "" {
		return items, nil
	}
	return items, &p.Next
}
