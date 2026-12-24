// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"context"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// EraseMember removes what chat keeps of a deleted account for the
// account itself: its status, saved messages, thread follows and answers
// to buttons and forms, and its place on poster lists. Its
// messages and reactions stay, by an account that no longer resolves.
// The channels it alone owned pass on, so someone manages them
// (docs/adr/0016-retention-and-personal-data.md): a public one to the
// admins, a private or end-to-end encrypted one to its longest-standing
// remaining member, since being admin opens no private conversation; with
// nobody left to take it, the channel is archived. Each hand-over leaves
// a system message and an audit entry. It checks no caller; the asking
// module does.
func (s *Service) EraseMember(ctx context.Context, userID uuid.UUID, admins []uuid.UUID) error {
	var handed []handOver
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		channels, err := tx.OwnedChannels(ctx, userID)
		if err != nil {
			return err
		}
		for _, channelID := range channels {
			h, changed, err := s.handOver(ctx, tx, events, channelID, userID, admins)
			if err != nil {
				return err
			}
			if changed {
				handed = append(handed, h)
			}
		}
		held, err := s.k.HeldNow(ctx, tx)
		if err != nil {
			return err
		}
		if err := tx.ErasePersonal(ctx, userID, held); err != nil {
			return err
		}
		// Its announcement channels' lists change: their readers refetch.
		posting, err := tx.ForgetPoster(ctx, chat.Poster{Kind: chat.PosterAccount, ID: userID})
		if err != nil {
			return err
		}
		for _, channelID := range posting {
			events.Add(chat.ChannelEvent(chat.ChannelUpdated, channelID))
		}
		events.Add(chat.StatusEvent(userID))
		return nil
	})
	if err != nil {
		return err
	}
	p, _ := identity.PrincipalFrom(ctx)
	for _, h := range handed {
		s.k.Record(ctx, p, audit.ChannelUpdated, chat.ChannelTarget(h.channelID), h.details(userID))
	}
	return nil
}

// handOver is what became of a channel an erased account alone owned:
// its new owners, or archived when it had nobody to take it.
type handOver struct {
	channelID uuid.UUID
	owners    []uuid.UUID
	archived  bool
}

// details are the audit entry's: the erased account, and the new owners
// or the archive.
func (h handOver) details(erased uuid.UUID) map[string]string {
	d := map[string]string{"reason": "owner_erased", "erased": erased.String()}
	if h.archived {
		d["fields"], d["archived"] = "archived", "true"
		return d
	}
	owners := make([]string, len(h.owners))
	for i, id := range h.owners {
		owners[i] = id.String()
	}
	d["fields"], d["owners"] = "owners", strings.Join(owners, ",")
	return d
}

// handOver passes a channel the erased account owns on, in its lock,
// when the account owns it alone: a public one to the admins, a private
// or encrypted one to its successor, and archives it when there is no
// one. Whether it owns it alone is read in the lock, which a co-owner
// leaving takes too, so the channel is never left without an owner.
// changed is false when nothing changed: another owner stays, or the
// channel was archived already and nobody takes it. The system messages
// name the erased account as their author: its leaving made the change.
func (s *Service) handOver(ctx context.Context, tx Store, events *chat.Events, channelID, erased uuid.UUID, admins []uuid.UUID) (handOver, bool, error) {
	h := handOver{channelID: channelID}
	c, err := tx.ChannelForUpdate(ctx, channelID)
	if err != nil {
		return h, false, err
	}
	members, err := tx.MembersOfChannel(ctx, channelID)
	if err != nil || slices.ContainsFunc(members, func(m chat.Member) bool { return m.Role == chat.RoleOwner && m.UserID != erased }) {
		return h, false, err
	}
	now := s.k.Now()
	h.owners = admins
	if c.Kind != chat.KindPublic || c.Encrypted {
		if h.owners, err = s.successor(ctx, members, erased); err != nil {
			return h, false, err
		}
	}
	if len(h.owners) == 0 {
		if c.Archived() {
			return h, false, nil
		}
		h.archived, c.ArchivedAt = true, &now
		if err := tx.UpdateChannel(ctx, c); err != nil {
			return h, false, err
		}
		events.Add(chat.ChannelEvent(chat.ChannelUpdated, channelID))
		return h, true, chat.PostSystem(ctx, tx, channelID, erased, now, chat.System{Kind: chat.SystemArchived})
	}
	for _, owner := range h.owners {
		if err := tx.MakeOwner(ctx, channelID, owner, now); err != nil {
			return h, false, err
		}
		if err := chat.PostSystem(ctx, tx, channelID, erased, now, chat.System{Kind: chat.SystemAdded, UserID: owner, Owner: true}); err != nil {
			return h, false, err
		}
		events.Add(chat.ChannelEvent(chat.MemberAdded, channelID))
		events.ToMembers([]chat.Member{{ChannelID: channelID, UserID: owner}})
	}
	return h, true, nil
}

// successor is the member who takes over a private or encrypted channel
// from the erased account: the one who joined it first among the enabled
// people who are no guests among its members; none when nobody is left.
func (s *Service) successor(ctx context.Context, members []chat.Member, erased uuid.UUID) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	for _, m := range members { // by joined_at, then id
		if m.UserID != erased {
			ids = append(ids, m.UserID)
		}
	}
	accounts := s.k.Accounts()
	active, err := accounts.ActiveOf(ctx, ids)
	if err != nil || len(active) == 0 {
		return nil, err
	}
	kinds, err := accounts.Kinds(ctx, active)
	if err != nil {
		return nil, err
	}
	guests, err := accounts.Guests(ctx, active)
	if err != nil {
		return nil, err
	}
	for _, id := range active { // ActiveOf keeps the order
		if kinds[id] == identity.KindPerson && !slices.Contains(guests, id) {
			return []uuid.UUID{id}, nil
		}
	}
	return nil, nil
}
