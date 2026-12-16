// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memory

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// PersonalData is what the module keeps of one person, for their export:
// their notes in full, and the entries that name them as owner, as
// proposer, as the one an assistant proposed for or as who confirmed.
type PersonalData struct {
	Notes   []Note
	Entries []Entry
}

// AllOf reads everything of one person for their export (ADR 0016). It
// checks no caller; compliance does.
func (s *Service) AllOf(ctx context.Context, userID uuid.UUID) (PersonalData, error) {
	return s.p.Store.PersonalData(ctx, userID)
}

// ErasePerson deletes a deleted account's notes and makes the channels'
// entries name it no more: the entries stay, as its messages do. An entry
// of a message a legal hold keeps keeps the name too (ADR 0023): the
// holds are read under chat.HoldsLock in the erasure's transaction. It
// returns how many entries still name the person, which the erasure
// names (GDPR Art. 17(3)(e)). Its reminders and notifications go with the
// reminders and notify modules. It checks no caller; compliance does.
func (s *Service) ErasePerson(ctx context.Context, userID uuid.UUID) (int, error) {
	kept := 0
	err := s.InTx(ctx, func(ctx context.Context, tx Store, _ *Emitter) error {
		held, err := s.heldIn(ctx, tx, func(ctx context.Context) ([]uuid.UUID, error) { return tx.NamingMessages(ctx, []uuid.UUID{userID}) })
		if err != nil {
			return err
		}
		kept, err = tx.ErasePerson(ctx, userID, held)
		return err
	})
	return kept, err
}

// Expiry is what the retention sweep removes: entries proposed before a
// time, in one channel, or else in every channel.
type Expiry struct {
	Before  time.Time
	Channel uuid.UUID
}

// Expire removes the entries a channel no longer keeps: an entry follows
// its channel's retention from when it was proposed. An entry of a
// message a legal hold covers stays (Held, under chat.HoldsLock). Each
// batch tells its channels (channel-entries.changed), and an expired action item's
// reminder goes too. It checks no caller; compliance does.
func (s *Service) Expire(ctx context.Context, e Expiry) (int, error) {
	n := 0
	for {
		expired, err := s.expireOnce(ctx, e)
		if err != nil {
			return n, err
		}
		for _, x := range expired {
			s.DropReminder(ctx, x)
		}
		n += len(expired)
		if len(expired) < expireBatch || ctx.Err() != nil {
			return n, ctx.Err()
		}
	}
}

// ForgetMessage follows a deleted message: the proposals linked to it go,
// and the confirmed entries stay without the link, since a person
// confirmed them as the channel's record. A message a legal hold keeps
// keeps its entries and their link. It checks no caller: the module
// hears message.deleted and calls it, again to no effect should the
// event come twice.
func (s *Service) ForgetMessage(ctx context.Context, messageID uuid.UUID) error {
	if messageID == (uuid.UUID{}) {
		return nil
	}
	return s.InTx(ctx, func(ctx context.Context, tx Store, events *Emitter) error {
		if err := tx.LockHolds(ctx); err != nil {
			return err
		}
		if held, err := s.heldAmong(ctx, []uuid.UUID{messageID}); err != nil || len(held) > 0 {
			return err
		}
		dropped, unlinked, err := tx.ForgetMessage(ctx, messageID, s.p.Now())
		for _, e := range append(dropped, unlinked...) {
			events.Add(EntryEvent(e))
		}
		return err
	})
}

// heldIn locks the holds in tx and asks chat which of the messages a
// removal considers a hold keeps, read once it holds the lock.
func (s *Service) heldIn(ctx context.Context, tx Store, messages func(context.Context) ([]uuid.UUID, error)) (HeldCheck, error) {
	if err := tx.LockHolds(ctx); err != nil {
		return HeldCheck{}, err
	}
	ids, err := messages(ctx)
	if err != nil {
		return HeldCheck{}, err
	}
	keep, err := s.heldAmong(ctx, ids)
	return HeldCheck{Checked: ids, Keep: keep}, err
}

// heldAmong asks chat which of ids a hold keeps; the caller holds the
// lock.
func (s *Service) heldAmong(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if s.held == nil {
		return nil, errNoHolds
	}
	return s.held(ctx, ids)
}

// errNoHolds is a retention without chat's answer on holds: it removes
// nothing rather than what a hold may keep.
var errNoHolds = errors.New("memory: no answer on legal holds (WithHolds)")

// expireOnce removes one batch of Expire in a transaction and tells the
// channels it touched.
func (s *Service) expireOnce(ctx context.Context, e Expiry) ([]Entry, error) {
	var expired []Entry
	err := s.InTx(ctx, func(ctx context.Context, tx Store, events *Emitter) error {
		held, err := s.heldIn(ctx, tx, func(ctx context.Context) ([]uuid.UUID, error) { return tx.ExpiringMessages(ctx, e) })
		if err != nil {
			return err
		}
		if expired, err = tx.ExpireEntries(ctx, e, held, expireBatch); err != nil {
			return err
		}
		tellChannels(events, expired)
		return nil
	})
	return expired, err
}

// Identity tells which accounts are erased: a page of them by id, and
// which of some ids it knows; identity's records service is one.
type Identity interface {
	ErasedAfter(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error)
	AccountsOf(ctx context.Context, ids []uuid.UUID) ([]identity.User, error)
}

// errNoIdentity is a sweep that cannot tell which accounts are erased.
var errNoIdentity = errors.New("memory: no answer on erased accounts (identity's records)")

// sweepPage is how many ids ForgetErased reads and clears at once.
const sweepPage = 1000

// ForgetErased finishes the erasures a legal hold held back: once no hold
// keeps their entries, the names of erased accounts go. It reads
// identity's erased accounts a page at a time and clears their names by
// id, so a sweep costs what the erasures cost, not what the record does.
// It checks no caller; compliance does.
func (s *Service) ForgetErased(ctx context.Context, people Identity) error {
	if people == nil {
		return errNoIdentity
	}
	err := s.forgetPages(ctx, people.ErasedAfter, func(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) { return ids, nil })
	if err != nil || !s.demo {
		return err
	}
	// Identity deletes an account's row for good only for an erased demo
	// visitor (identity.forget_demo_visitor); every other erased account
	// stays in its list. So only a demo instance, whose record is small,
	// also reads the names on the entries for the ids identity no longer
	// knows.
	return s.forgetPages(ctx, s.p.Store.NamedPeople, func(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
		known, err := people.AccountsOf(ctx, ids)
		return identity.ErasedAmong(ids, known), err
	})
}

// forgetPages reads ids a page at a time from list and clears the names
// of those erased says are erased accounts, under chat.HoldsLock with the
// holds read in the transaction (heldIn).
func (s *Service) forgetPages(
	ctx context.Context, list func(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error),
	erased func(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error),
) error {
	for after := (uuid.UUID{}); ; {
		page, err := list(ctx, after, s.sweepPage)
		if err != nil || len(page) == 0 {
			return err
		}
		gone, err := erased(ctx, page)
		if err != nil {
			return err
		}
		if len(gone) > 0 {
			err = s.InTx(ctx, func(ctx context.Context, tx Store, _ *Emitter) error {
				held, err := s.heldIn(ctx, tx, func(ctx context.Context) ([]uuid.UUID, error) { return tx.NamingMessages(ctx, gone) })
				if err != nil {
					return err
				}
				return tx.ForgetErased(ctx, gone, held)
			})
			if err != nil {
				return err
			}
		}
		if len(page) < s.sweepPage {
			return nil
		}
		after = page[len(page)-1]
	}
}
