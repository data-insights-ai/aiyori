// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/observing"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Join adds the caller to a public channel.
func (s *Service) Join(ctx context.Context, channelID uuid.UUID) (chat.ChannelView, error) {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return chat.ChannelView{}, err
	}
	if a.Joined() {
		return a.View(), nil
	}
	if err := mayJoin(a); err != nil {
		return chat.ChannelView{}, err
	}
	m := chat.Member{ChannelID: channelID, UserID: a.Caller.UserID, Role: chat.RoleMember, JoinedAt: s.k.Now()}
	if _, err := s.addMember(ctx, a, m, mayJoin, false); err != nil {
		return chat.ChannelView{}, err
	}
	a.Member = &m
	return a.View(), nil
}

// mayJoin refuses joining a channel that is not public or is archived.
func mayJoin(a chat.Access) error {
	if a.Channel.Kind != chat.KindPublic || a.Channel.Archived() {
		return chat.ErrForbidden
	}
	return nil
}

// AddMember adds an account to a channel; any member may, not to a direct
// conversation, whose members are fixed. Only an admin adds a guest
// (docs/explanation/guests.md), as that opens the channel to someone from outside.
func (s *Service) AddMember(ctx context.Context, channelID, userID uuid.UUID) (chat.Member, error) {
	a, m, err := s.toAdd(ctx, channelID, userID)
	if err != nil {
		return chat.Member{}, err
	}
	if _, err := s.addMember(ctx, a, m, mayAdd, false); err != nil {
		return chat.Member{}, err
	}
	return s.store.Member(ctx, channelID, userID)
}

// toAdd checks that the caller may add userID to the channel and returns
// the membership it would add, naming the caller as who added it.
func (s *Service) toAdd(ctx context.Context, channelID, userID uuid.UUID) (chat.Access, chat.Member, error) {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return a, chat.Member{}, err
	}
	if err := mayAdd(a); err != nil {
		return a, chat.Member{}, err
	}
	if err := s.k.Active(ctx, []uuid.UUID{userID}); err != nil {
		return a, chat.Member{}, err
	}
	if guests, err := s.k.Accounts().Guests(ctx, []uuid.UUID{userID}); err != nil {
		return a, chat.Member{}, fmt.Errorf("check guests: %w", err)
	} else if len(guests) > 0 && !a.Caller.ActsAsAdmin() {
		return a, chat.Member{}, chat.ErrForbidden
	}
	m := chat.Member{ChannelID: channelID, UserID: userID, Role: chat.RoleMember, JoinedAt: s.k.Now(), AddedBy: a.Caller.UserID}
	return a, m, nil
}

// mayAdd refuses the caller bringing someone into the channel: one who
// does not read it, is neither member nor admin, or is no member of an
// encrypted one; and a direct conversation or an archived channel.
func mayAdd(a chat.Access) error {
	if !a.CanRead() {
		return chat.ErrNotFound
	}
	if !a.Joined() && !a.Admin() || a.Channel.Kind == chat.KindDirect || outsiderOfEncrypted(a) {
		return chat.ErrForbidden
	}
	if a.Channel.Archived() {
		return chat.ErrArchived
	}
	return nil
}

// addMember stores m, records it in a system message and tells the
// channel and the new member; a.Caller is who added them. may checks the
// add again on the channel and the caller's membership as they are in
// the transaction (stillMay): what the caller read before, a public
// channel, their membership, may have changed meanwhile. A person's
// service account becomes a member only where its owner is
// (docs/explanation/security.md): whoever adds it, and when it joins with
// its own key. added reports whether m was stored: a member already in it
// stays as they are, with no system message, event or audit entry, and
// counts as in by hand now, unless onlyNew.
func (s *Service) addMember(ctx context.Context, a chat.Access, m chat.Member, may func(chat.Access) error, onlyNew bool) (added bool, err error) {
	owner, err := s.k.Accounts().ServiceAccountOwner(ctx, m.UserID)
	if err != nil {
		return false, fmt.Errorf("look up the account's owner: %w", err)
	}
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		if err := stillMay(ctx, tx, a, may); err != nil {
			return err
		}
		// After stillMay's lock on the channel, which the owner's removal
		// waits for, so the owner cannot leave in between.
		if err := ownerIsMember(ctx, tx, m.ChannelID, owner); err != nil {
			return err
		}
		var err error
		if added, err = tx.InsertNewMember(ctx, m); err != nil || (onlyNew && !added) {
			return err
		}
		if !added {
			return byHand(ctx, tx, events, m)
		}
		ev := chat.ChannelEvent(chat.MemberAdded, m.ChannelID)
		ev.UserID = m.UserID
		events.Add(ev)
		events.ToMembers([]chat.Member{m})
		author, system := chat.Membership(ctx, m.UserID, true)
		if err := chat.PostSystem(ctx, tx, m.ChannelID, author, m.JoinedAt, system); err != nil {
			return err
		}
		_, err = tx.MarkAddedByHand(ctx, m.ChannelID, m.UserID)
		return err
	})
	if err != nil {
		return false, err
	}
	if added {
		s.k.Record(ctx, a.Caller, audit.MemberAdded, chat.MemberTarget(m.ChannelID, m.UserID), map[string]string{"role": string(m.Role)})
	}
	return added, nil
}

// byHand makes a member who came through a group one who is in by hand
// (docs/explanation/user-groups.md) and tells the channel's readers; any
// other member stays as they are.
func byHand(ctx context.Context, tx Store, events *chat.Events, m chat.Member) error {
	through, err := tx.MarkAddedByHand(ctx, m.ChannelID, m.UserID)
	if through {
		events.Add(chat.ChannelEvent(chat.GroupLinksChanged, m.ChannelID))
	}
	return err
}

// ownerIsMember refuses a person's service account a channel its owner
// (the zero UUID for any other account) is not a member of.
func ownerIsMember(ctx context.Context, tx Store, channelID, owner uuid.UUID) error {
	if owner == (uuid.UUID{}) {
		return nil
	}
	switch _, err := tx.Member(ctx, channelID, owner); {
	case errors.Is(err, chat.ErrNotFound):
		return fmt.Errorf("%w: a person's service account is only in channels its owner is in", chat.ErrForbidden)
	case err != nil:
		return err
	}
	return nil
}

// stillMay holds a's channel in tx (ChannelForKeyShare, which a change of
// kind, an archive or a removal waits for) and runs may on the channel
// and the caller's membership as they are now.
func stillMay(ctx context.Context, tx Store, a chat.Access, may func(chat.Access) error) error {
	c, err := tx.ChannelForKeyShare(ctx, a.Channel.ID)
	if err != nil {
		return err
	}
	a.Channel, a.Member = c, nil
	switch m, err := tx.Member(ctx, c.ID, a.Caller.UserID); {
	case err == nil:
		a.Member = &m
	case !errors.Is(err, chat.ErrNotFound):
		return err
	}
	return may(a)
}

// RemoveMember takes an account out of a channel: the caller themselves
// (leaving), or anyone when the caller owns the channel or is an admin.
// The last owner cannot leave, so a channel always has someone to manage
// it; the channel lock keeps two owners from leaving at the same moment.
func (s *Service) RemoveMember(ctx context.Context, channelID, userID uuid.UUID) error {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return err
	}
	if a.Channel.Kind == chat.KindDirect {
		return chat.ErrForbidden
	}
	self := userID == a.Caller.UserID
	if !self && !a.Owner() && !a.Admin() {
		return chat.ErrForbidden
	}
	if err := s.removeMember(ctx, a.Caller, channelID, userID, true); err != nil {
		return err
	}
	s.k.Record(ctx, a.Caller, audit.MemberRemoved, chat.MemberTarget(channelID, userID), map[string]string{"self": strconv.FormatBool(self)})
	return nil
}

// AdmitMember adds an account to a channel that no caller asks for: the
// account of a shared channel's other side when that side connects (the
// shares module checked the invitation), and a workspace workflow's
// account when its run first acts in a channel its label is on (the
// workflows module checked the label: labels.PlaceLabels). It checks no
// caller. The channel must not be direct and must still take messages.
func (s *Service) AdmitMember(ctx context.Context, channelID, userID uuid.UUID) error {
	c, err := s.store.ChannelByID(ctx, channelID)
	if err != nil {
		return err
	}
	p, _ := identity.PrincipalFrom(ctx)
	a := chat.Access{Caller: p, Channel: c}
	if err := mayAdmit(a); err != nil {
		return err
	}
	_, err = s.addMember(ctx, a, chat.Member{ChannelID: channelID, UserID: userID, Role: chat.RoleMember, JoinedAt: s.k.Now()}, mayAdmit, false)
	return err
}

// mayAdmit refuses admitting into a direct conversation or a channel that
// takes no messages.
func mayAdmit(a chat.Access) error {
	if a.Channel.Kind == chat.KindDirect {
		return chat.ErrForbidden
	}
	return chat.Writable(a.Channel)
}

// DropMember takes the account of a deleted integration out of a channel,
// for the deletion of the account that created it. It checks no caller;
// the asking module does. The entry names the caller when there is one.
func (s *Service) DropMember(ctx context.Context, channelID, userID uuid.UUID) error {
	p, _ := identity.PrincipalFrom(ctx)
	if err := s.removeMember(ctx, p, channelID, userID, false); err != nil {
		return err
	}
	s.k.Record(ctx, p, audit.MemberRemoved, chat.MemberTarget(channelID, userID), map[string]string{"self": "false"})
	return nil
}

// removeMember removes the member unless they are the last owner, with
// their own service accounts (RemoveWithOwned); an observer leaving sets
// the channel back to mention. byHand notes the removal, so a group
// membership from before it brings them back no more (docs/explanation/user-groups.md). It
// records the service accounts it took out, by p.
func (s *Service) removeMember(ctx context.Context, p identity.Principal, channelID, userID uuid.UUID, byHand bool) error {
	return s.removeMemberWith(ctx, p, channelID, userID, byHand, nil)
}

// removeMemberWith is removeMember when guard, run in the removal's
// transaction (nil for none), allows it.
func (s *Service) removeMemberWith(
	ctx context.Context, p identity.Principal, channelID, userID uuid.UUID, byHand bool, guard func(context.Context, Store) error,
) error {
	owned, err := s.k.Accounts().ServiceAccountsOwnedBy(ctx, userID)
	if err != nil {
		return fmt.Errorf("look up service accounts: %w", err)
	}
	var dropped []uuid.UUID
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		if guard != nil {
			if err := guard(ctx, tx); err != nil {
				return err
			}
		}
		var err error
		if dropped, err = RemoveWithOwned(ctx, tx, events, channelID, userID, owned, s.k.Now()); err != nil || !byHand {
			return err
		}
		return tx.MarkRemovedByHand(ctx, channelID, userID, s.k.Now())
	})
	if err == nil {
		RecordOwnedLeft(ctx, s.k, p, channelID, userID, dropped)
	}
	return err
}

// RecordOwnedLeft records the service accounts RemoveWithOwned took out of
// the channel with their owner, by p (zero for the system).
func RecordOwnedLeft(ctx context.Context, k chat.Kernel, p identity.Principal, channelID, owner uuid.UUID, dropped []uuid.UUID) {
	for _, id := range dropped {
		k.Record(ctx, p, audit.MemberRemoved, chat.MemberTarget(channelID, id), map[string]string{"self": "false", "owner": owner.String()})
	}
}

// RemoveIn takes userID out of the channel in tx at at: its observer goes,
// the channel and the person hear it, a channel records it in a system
// message, and what notified them of it no longer waits; the last owner
// stays (ErrConflict). The channel is locked first.
func RemoveIn(ctx context.Context, tx Store, events *chat.Events, channelID, userID uuid.UUID, at time.Time) error {
	c, err := tx.ChannelForUpdate(ctx, channelID)
	if err != nil {
		return err
	}
	if err := observing.DropObserver(ctx, tx, events, c, userID); err != nil {
		return err
	}
	members, err := tx.MembersOfChannel(ctx, channelID)
	if err != nil {
		return err
	}
	if lastOwner(members, userID) {
		return fmt.Errorf("%w: the last owner cannot leave; archive the channel instead", chat.ErrConflict)
	}
	if c.Kind != chat.KindDirect {
		author, system := chat.Membership(ctx, userID, false)
		if err := chat.PostSystem(ctx, tx, channelID, author, at, system); err != nil {
			return err
		}
	}
	// The relay also ends the removed person's subscription.
	ev := chat.ChannelEvent(chat.MemberRemoved, channelID)
	ev.UserID = userID
	events.Add(ev)
	events.ToMembers([]chat.Member{{ChannelID: channelID, UserID: userID}})
	// What notified them of the conversation no longer waits for them.
	if err := tx.Notify(ctx, notify.Gone{UserID: userID, ChannelID: channelID}); err != nil {
		return err
	}
	return tx.DeleteMember(ctx, channelID, userID)
}

// RemoveWithOwned is RemoveIn, and takes the person's own service accounts
// (owned, from chat.Accounts.ServiceAccountsOwnedBy) out of the channel with
// them, so none reads on where its owner no longer does. One that is the
// channel's last owner stays: it created the channel itself. It returns
// the accounts it took out besides userID.
func RemoveWithOwned(
	ctx context.Context, tx Store, events *chat.Events, channelID, userID uuid.UUID, owned []uuid.UUID, at time.Time,
) ([]uuid.UUID, error) {
	if err := RemoveIn(ctx, tx, events, channelID, userID, at); err != nil || len(owned) == 0 {
		return nil, err
	}
	members, err := tx.MembersOfChannel(ctx, channelID)
	if err != nil {
		return nil, err
	}
	var out []uuid.UUID
	for _, id := range owned {
		if !slices.ContainsFunc(members, func(m chat.Member) bool { return m.UserID == id }) || lastOwner(members, id) {
			continue
		}
		if err := RemoveIn(ctx, tx, events, channelID, id, at); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

func lastOwner(members []chat.Member, userID uuid.UUID) bool {
	owners, leaving := 0, false
	for _, m := range members {
		if m.Role == chat.RoleOwner {
			owners++
			leaving = leaving || m.UserID == userID
		}
	}
	return leaving && owners == 1
}

// outsiderOfEncrypted is a caller who is not a member of an end-to-end
// encrypted channel, an admin too: only a member brings someone in, as
// only a member's browser can add their devices to the group, and a
// person put in by the server would be one the members never chose
// (ADR 0006).
func outsiderOfEncrypted(a chat.Access) bool {
	return a.Channel.Encrypted && !a.Joined()
}
