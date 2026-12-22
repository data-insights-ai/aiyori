// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memory

import (
	"context"
	"slices"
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
// a legal hold covers keeps the name, and so does what the hold kept of
// one that changed (docs/explanation/legal-holds.md): the holds are read
// under chat.HoldsLock in the erasure's transaction. It returns how many
// of both still name the person, which the erasure names (GDPR Art.
// 17(3)(e)). Its reminders and notifications go with the
// reminders and notify modules. It checks no caller; compliance does.
func (s *Service) ErasePerson(ctx context.Context, userID uuid.UUID) (int, error) {
	kept := 0
	err := s.InTx(ctx, func(ctx context.Context, tx Store, _ *Emitter) error {
		free, err := s.unheldNaming(ctx, tx, []uuid.UUID{userID})
		if err != nil {
			return err
		}
		if kept, err = tx.ErasePerson(ctx, userID, free); err != nil {
			return err
		}
		former, err := s.releaseOf(ctx, tx, userID)
		kept += former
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
// its channel's retention from when it was proposed. An entry a legal
// hold covers stays (Coverage, under chat.HoldsLock). Each
// batch tells its channels (channel-entries.changed), and an expired action item's
// reminder goes too. It checks no caller; compliance does.
func (s *Service) Expire(ctx context.Context, e Expiry) (int, error) {
	n := 0
	for after := (uuid.UUID{}); ; {
		page, expired, err := s.expireOnce(ctx, e, after)
		if err != nil {
			return n, err
		}
		for _, x := range expired {
			s.DropReminder(ctx, x)
		}
		n += len(expired)
		if len(page) < expireBatch || ctx.Err() != nil {
			return n, ctx.Err()
		}
		after = page[len(page)-1].ID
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
// keeps its entries and their link; of an entry a hold covers for its
// people, what it was is kept (Keep). It checks no caller: the module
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
		linked, err := tx.EntriesOfMessage(ctx, messageID)
		if err != nil || len(linked) == 0 {
			return err
		}
		if held, err := s.keepUnlinked(ctx, tx, messageID, linked); err != nil || held {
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

// unheldNaming locks the holds in tx and returns those of the entries that
// name people no hold covers, read once it holds the lock.
func (s *Service) unheldNaming(ctx context.Context, tx Store, people []uuid.UUID) ([]uuid.UUID, error) {
	if err := tx.LockHolds(ctx); err != nil {
		return nil, err
	}
	naming, err := tx.NamingEntries(ctx, people)
	if err != nil {
		return nil, err
	}
	return s.unheld(ctx, naming)
}

// expireOnce checks the batch of Expire after the cursor, removes what no
// hold covers in a transaction and tells the channels it touched.
func (s *Service) expireOnce(ctx context.Context, e Expiry, after uuid.UUID) (page, expired []Entry, err error) {
	err = s.InTx(ctx, func(ctx context.Context, tx Store, events *Emitter) error {
		if err := tx.LockHolds(ctx); err != nil {
			return err
		}
		var err error
		if page, err = tx.ExpiringEntries(ctx, e, after, expireBatch); err != nil {
			return err
		}
		free, err := s.unheld(ctx, page)
		if err != nil || len(free) == 0 {
			return err
		}
		if err := tx.DeleteEntries(ctx, free); err != nil {
			return err
		}
		expired = slices.DeleteFunc(slices.Clone(page), func(e Entry) bool { return !slices.Contains(free, e.ID) })
		tellChannels(events, expired)
		return nil
	})
	return page, expired, err
}

// Identity tells the sweep which accounts are erased; identity's records
// service is one.
type Identity = identity.Erasures

// ForgetErased finishes the erasures a legal hold held back: once no hold
// keeps their entries, the names of erased accounts go (identity.ErasedSweep),
// each page under chat.HoldsLock with the holds read in the transaction
// (unheldNaming). It checks no caller; compliance does.
func (s *Service) ForgetErased(ctx context.Context, people Identity) error {
	sweep := identity.ErasedSweep{Erasures: people, Named: s.p.Store.NamedPeople, Demo: s.demo, Page: s.sweepPage}
	_, err := sweep.Forget(ctx, func(ctx context.Context, gone []uuid.UUID) (int, error) {
		return 0, s.InTx(ctx, func(ctx context.Context, tx Store, _ *Emitter) error {
			free, err := s.unheldNaming(ctx, tx, gone)
			if err != nil {
				return err
			}
			return tx.ForgetErased(ctx, gone, free)
		})
	})
	return err
}
