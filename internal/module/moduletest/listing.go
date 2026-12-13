// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package moduletest

import (
	"cmp"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// Item is what a fake store's list reads of a row: its id, owner and
// channel (the zero UUID for a text reminder).
type Item struct{ ID, User, Channel uuid.UUID }

// ListOf is the page of the user's rows after the cursor, by id; with
// channels not nil only rows in them, as the SQL does.
func ListOf[T any](items map[uuid.UUID]T, userID, after uuid.UUID, channels []uuid.UUID, limit int, key func(T) Item) []T {
	var out []T
	for _, row := range items {
		k := key(row)
		if k.User == userID && k.ID.Compare(after) > 0 && (channels == nil || slices.Contains(channels, k.Channel)) {
			out = append(out, row)
		}
	}
	slices.SortFunc(out, func(a, b T) int { return key(a).ID.Compare(key(b).ID) })
	return out[:min(limit, len(out))]
}

// Keyed is the page l asks for, by time and id (descending when desc)
// behind l.After; with l.Channels only rows in them, as the SQL does.
func Keyed[T any](items map[uuid.UUID]T, l module.Listing, desc bool, key func(T) (Item, time.Time)) []T {
	order := func(a, b T) int {
		ka, ta := key(a)
		kb, tb := key(b)
		c := cmp.Or(ta.Compare(tb), ka.ID.Compare(kb.ID))
		if desc {
			return -c
		}
		return c
	}
	var out []T
	for _, row := range items {
		k, at := key(row)
		behind := l.After == nil
		if !behind {
			c := cmp.Or(at.Compare(l.After.At), k.ID.Compare(l.After.ID))
			behind = (desc && c < 0) || (!desc && c > 0)
		}
		if k.User == l.UserID && behind && (l.Channels == nil || slices.Contains(l.Channels, k.Channel)) {
			out = append(out, row)
		}
	}
	slices.SortFunc(out, order)
	return out[:min(l.Limit, len(out))]
}

// Count counts the items that match.
func Count[T any](items map[uuid.UUID]T, match func(T) bool) int {
	n := 0
	for _, it := range items {
		if match(it) {
			n++
		}
	}
	return n
}
