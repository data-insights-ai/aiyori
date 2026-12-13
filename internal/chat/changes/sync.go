// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changes

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Synced is what changed for a person since a cursor.
type Synced struct {
	// Cursor is what the caller gives next time.
	Cursor string
	// Reset says the cursor was none, of another database, too old, or
	// behind more personal changes than are returned: Channels are then
	// all of the person's conversations that ever changed, Personal is
	// empty, and the caller loads its other state anew.
	Reset bool
	// Channels are the conversations whose head moved, by id.
	Channels []chat.Head
	// Threads are the followed threads whose position moved, in the
	// person's conversations; none with Reset.
	Threads []chat.ThreadHead
	// Personal are the changes told on the person's own topic, oldest
	// first.
	Personal []Personal
}

// Sync returns what changed for the caller since cursor: the positions of
// their conversations and followed threads that changed and what chat
// told them on their own topic. A key limited to channels gets those
// channels, their threads, and of the personal changes the ones that
// name one of them. The same change may
// come twice, when a transaction was still running at the cursor; a
// caller drops it by its position. It is what a client does when it was
// away longer than the realtime connection remembers, and how a caller
// without a connection follows its conversations.
func (s *Service) Sync(ctx context.Context, cursor string) (Synced, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Synced{}, err
	}
	var reach []uuid.UUID
	if p.Limited() {
		reach = p.Channels
	}
	// The next cursor is taken before reading, so nothing that commits
	// meanwhile falls between this read and the next.
	point, err := s.store.SyncPoint(ctx)
	if err != nil {
		return Synced{}, err
	}
	now := s.k.Now()
	out := Synced{Cursor: encode(point, now)}
	xmin, ok := decode(cursor, point.Epoch, now)
	if ok {
		if out.Personal, err = s.store.PersonalSince(ctx, p.UserID, xmin, MaxPersonal+1); err != nil {
			return Synced{}, err
		}
		ok = len(out.Personal) <= MaxPersonal
	}
	if !ok {
		out.Reset, out.Personal, xmin = true, nil, 0
	}
	if out.Channels, err = s.store.HeadsSince(ctx, p.UserID, xmin, reach); err != nil {
		return Synced{}, err
	}
	// After a reset the caller loads its followed threads anew; every one
	// that ever got news would be listed.
	if !out.Reset {
		if out.Threads, err = s.store.ThreadsSince(ctx, p.UserID, xmin, reach); err != nil {
			return Synced{}, err
		}
	}
	if reach != nil {
		out.Personal = slices.DeleteFunc(out.Personal, func(c Personal) bool { return !slices.Contains(reach, c.ChannelID) })
	}
	return out, nil
}

// A cursor is the database's name, the oldest transaction then running
// and when it was given, as text a caller passes back unread.
func encode(p Point, at time.Time) string {
	return p.Epoch + "." + strconv.FormatUint(p.Xmin, 10) + "." + strconv.FormatInt(at.Unix(), 10)
}

// decode reads a cursor of this database that is not older than the
// changes are kept, less an hour for the sweep that prunes them; false
// for any other, which resets the caller.
func decode(cursor string, epoch string, now time.Time) (uint64, bool) {
	parts := strings.Split(cursor, ".")
	if len(parts) != 3 || parts[0] != epoch {
		return 0, false
	}
	xmin, err := strconv.ParseUint(parts[1], 10, 64)
	if err != nil {
		return 0, false
	}
	at, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || now.Sub(time.Unix(at, 0)) > Kept-time.Hour {
		return 0, false
	}
	return xmin, true
}
