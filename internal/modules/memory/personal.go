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
// of a message a legal hold keeps keeps the name too (docs/explanation/legal-holds.md): the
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

// PruneRejections removes the rejections kept longer than KeepRejections
// before now, which no open run can read any more. They name no person
// and follow no channel's retention, so the sweep prunes them on every
// host, once per sweep. It checks no caller; compliance does.
func (s *Service) PruneRejections(ctx context.Context, now time.Time) error {
	return s.p.Store.ForgetRejections(ctx, now.Add(-KeepRejections))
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
		if err != nil {
			return err
		}
		for _, e := range append(dropped, unlinked...) {
			events.Add(EntryEvent(e, ""))
		}
		for _, e := range dropped {
			if err := TellDecided(ctx, tx, events, e, true, s.p.Now()); err != nil {
				return err
			}
		}
		return nil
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

// Identity tells the sweep which accounts are erased; identity's records
// service is one.
type Identity = identity.Erasures

// ForgetErased finishes the erasures a legal hold held back: once no hold
// keeps their entries, the names of erased accounts go (identity.ErasedSweep),
// each page under chat.HoldsLock with the holds read in the transaction
// (heldIn). It checks no caller; compliance does.
func (s *Service) ForgetErased(ctx context.Context, people Identity) error {
	sweep := identity.ErasedSweep{Erasures: people, Named: s.p.Store.NamedPeople, Demo: s.demo, Page: s.sweepPage}
	_, err := sweep.Forget(ctx, func(ctx context.Context, gone []uuid.UUID) (int, error) {
		return 0, s.InTx(ctx, func(ctx context.Context, tx Store, _ *Emitter) error {
			held, err := s.heldIn(ctx, tx, func(ctx context.Context) ([]uuid.UUID, error) { return tx.NamingMessages(ctx, gone) })
			if err != nil {
				return err
			}
			return tx.ForgetErased(ctx, gone, held)
		})
	})
	return err
}
