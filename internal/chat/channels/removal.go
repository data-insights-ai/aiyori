// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels

import (
	"context"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/observing"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// How members leave a channel: by hand one at a time, and everyone who
// came through a group at once when its link goes (internal/chat/grouplinks).

// RemoveWithOwned takes people out of the channel in tx at at, and with
// each the service accounts of their own (owned, from
// chat.Accounts.ServiceAccountsOf), so none reads on where its owner no
// longer does. The channel's last owner stays: ErrConflict for one of
// people, while an account that created the channel itself is kept. It
// returns the accounts it took out besides people, by owner. However many
// they are, it asks the database a fixed number of times: the channel is
// locked meanwhile, first, and posting there waits.
func RemoveWithOwned(
	ctx context.Context, tx Store, events *chat.Events, channelID uuid.UUID, people []uuid.UUID, owned map[uuid.UUID][]uuid.UUID, at time.Time,
) (map[uuid.UUID][]uuid.UUID, error) {
	if len(people) == 0 {
		return nil, nil
	}
	c, err := tx.ChannelForUpdate(ctx, channelID)
	if err != nil {
		return nil, err
	}
	members, err := tx.MembersOfChannel(ctx, channelID)
	if err != nil {
		return nil, err
	}
	in := staying(members)
	for _, id := range people {
		if in.lastOwner(id) {
			return nil, fmt.Errorf("%w: the last owner cannot leave; archive the channel instead", chat.ErrConflict)
		}
		if !in.take(id) {
			return nil, chat.ErrNotFound
		}
	}
	leaving, withThem := slices.Clone(people), map[uuid.UUID][]uuid.UUID{}
	for _, owner := range people {
		for _, id := range owned[owner] {
			if !in.lastOwner(id) && in.take(id) {
				leaving = append(leaving, id)
				withThem[owner] = append(withThem[owner], id)
			}
		}
	}
	return withThem, remove(ctx, tx, events, c, leaving, at)
}

// roles are the members not taken out yet, with their role.
type roles map[uuid.UUID]chat.Role

func staying(members []chat.Member) roles {
	in := make(roles, len(members))
	for _, m := range members {
		in[m.UserID] = m.Role
	}
	return in
}

func (in roles) take(id uuid.UUID) bool {
	_, ok := in[id]
	delete(in, id)
	return ok
}

func (in roles) lastOwner(id uuid.UUID) bool {
	if in[id] != chat.RoleOwner {
		return false
	}
	for other, role := range in {
		if other != id && role == chat.RoleOwner {
			return false
		}
	}
	return true
}

// remove takes members out of the locked channel c: its observer goes, the
// channel and each of them hear it, a channel records each in a system
// message, and what notified them of it no longer waits.
func remove(ctx context.Context, tx Store, events *chat.Events, c chat.Channel, leaving []uuid.UUID, at time.Time) error {
	if slices.Contains(leaving, c.ObserverID) {
		if err := observing.DropObserver(ctx, tx, events, c, c.ObserverID); err != nil {
			return err
		}
	}
	var lines []chat.Message
	gone := make([]notify.Message, len(leaving))
	told := make([]chat.Member, len(leaving))
	for i, id := range leaving {
		if c.Kind != chat.KindDirect {
			author, system := chat.Membership(ctx, id, false)
			lines = append(lines, chat.SystemLine(c.ID, author, at, system))
		}
		// The relay also ends the removed person's subscription.
		ev := chat.ChannelEvent(chat.MemberRemoved, c.ID)
		ev.UserID = id
		events.Add(ev)
		gone[i] = notify.Gone{UserID: id, ChannelID: c.ID}
		told[i] = chat.Member{ChannelID: c.ID, UserID: id}
	}
	events.ToMembers(told)
	if err := tx.InsertSystemLines(ctx, lines); err != nil {
		return err
	}
	// What notified them of the conversation no longer waits for them.
	if err := tx.Notify(ctx, gone...); err != nil {
		return err
	}
	return tx.DeleteMembers(ctx, c.ID, leaving)
}

// RecordOwnedLeft records the service accounts RemoveWithOwned took out of
// the channel with their owner, by p (zero for the system).
func RecordOwnedLeft(ctx context.Context, k chat.Kernel, p identity.Principal, channelID, owner uuid.UUID, dropped []uuid.UUID) {
	for _, id := range dropped {
		k.Record(ctx, p, audit.MemberRemoved, chat.MemberTarget(channelID, id), map[string]string{"self": "false", "owner": owner.String()})
	}
}
