// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// CommitsKept is how long a commit is kept at most: the versions are the
// history, commits only bring devices up to date. A device away longer
// brings its text as a new document.
const CommitsKept = 90 * 24 * time.Hour

// sweepPage is how many documents a sweep looks for at once.
const sweepPage = 100

// Cut is what a sweep removes of the documents of Channel, or of every
// conversation for the zero id: commits sent before Commits and versions
// and automation's edits written before Versions, none for a zero time,
// and always what a legal hold alone kept of edits. The entries of a sealed
// document go by Versions, as its snapshots are its versions.
type Cut struct {
	Channel           uuid.UUID
	Commits, Versions time.Time
}

// Removed counts what a sweep removed: whole documents, and documents it
// removed commits or versions of.
type Removed struct{ Documents, Pruned int }

// Expire applies the retention (ADR 0016). A document whose last change is
// older than its conversation's period goes as a whole, with its message
// and thread; of the others the versions and automation's edits, with the text they
// replaced or suggest, follow the period from when each
// was written, and commits go with it or after CommitsKept. What a legal
// hold covers stays whole; what it alone kept of edits goes once none does. It checks no caller; compliance does.
func (s *Service) Expire(ctx context.Context, now time.Time, expiries []records.Expiry) (Removed, error) {
	var out Removed
	var errs []error
	cuts := []Cut{{Commits: now.Add(-CommitsKept)}}
	for _, e := range expiries {
		n, err := s.expireWhole(ctx, e)
		out.Documents += n
		errs = append(errs, err)
		cuts = append(cuts, Cut{Channel: e.Channel, Commits: e.Before, Versions: e.Before})
	}
	for _, c := range cuts {
		n, err := s.prune(ctx, c)
		out.Pruned += n
		errs = append(errs, err)
	}
	return out, errors.Join(errs...)
}

// expireWhole removes the documents nobody changed since e.Before, but a
// channel's document: its text stays, as the channel's topic does, and only
// its history is pruned. One that was replaced counts from then on.
func (s *Service) expireWhole(ctx context.Context, e records.Expiry) (int, error) {
	due := func(d Document) bool { return !d.ChannelDocument && d.UpdatedAt.Before(e.Before) }
	return s.each(ctx, func(ctx context.Context, after uuid.UUID) ([]uuid.UUID, error) {
		return s.store.Expiring(ctx, e, after, sweepPage)
	}, func(ctx context.Context, id uuid.UUID) (bool, error) { return s.removeWhole(ctx, id, due) })
}

func (s *Service) prune(ctx context.Context, c Cut) (int, error) {
	return s.each(ctx, func(ctx context.Context, after uuid.UUID) ([]uuid.UUID, error) {
		return s.store.Prunable(ctx, c, after, sweepPage)
	}, func(ctx context.Context, id uuid.UUID) (bool, error) {
		return swept(s.unlessHeld(ctx, id, func(ctx context.Context, tx Store, _ Document) error { return tx.Prune(ctx, id, c) }))
	})
}

// each hands every document list names to do, by id, and counts those it
// did. One that fails does not hold up the others.
func (s *Service) each(
	ctx context.Context, list func(ctx context.Context, after uuid.UUID) ([]uuid.UUID, error), do func(ctx context.Context, id uuid.UUID) (bool, error),
) (int, error) {
	n := 0
	var errs []error
	for after := (uuid.UUID{}); ; {
		page, err := list(ctx, after)
		if err != nil {
			return n, errors.Join(append(errs, err)...)
		}
		for _, id := range page {
			ok, err := do(ctx, id)
			if ok {
				n++
			}
			errs = append(errs, err)
			if ctx.Err() != nil {
				return n, errors.Join(errs...)
			}
		}
		if len(page) < sweepPage {
			return n, errors.Join(errs...)
		}
		after = page[len(page)-1]
	}
}

// errSkip ends a sweep's transaction on a document without a change.
var errSkip = errors.New("documents: nothing to do")

// unlessHeld runs fn on the document, locked and read anew, in a
// transaction, and reports whether it did: not when a hold keeps the
// document (ErrKept), nor when it is gone or fn says errSkip.
func (s *Service) unlessHeld(ctx context.Context, id uuid.UUID, fn func(context.Context, Store, Document) error) (bool, error) {
	err := s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.Lock(ctx, id); err != nil {
			return err
		}
		d, err := tx.Document(ctx, id)
		if err != nil {
			return err
		}
		held, err := s.held(ctx, tx, d)
		if err != nil {
			return err
		}
		if len(held) > 0 {
			return ErrKept
		}
		return fn(ctx, tx, d)
	})
	if errors.Is(err, ErrNotFound) || errors.Is(err, errSkip) {
		return false, nil
	}
	return err == nil, err
}

// removeEdits removes edits of d, which tx locked, and answers how many
// there were. Those of a document a legal hold covers go for everyone but
// its export: the text they replaced and whom they name may be nowhere else.
func (s *Service) removeEdits(ctx context.Context, tx Store, d Document, ids []uuid.UUID) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	held, err := s.held(ctx, tx, d)
	if err != nil {
		return 0, err
	}
	return tx.DeleteEdits(ctx, ids, len(held) > 0)
}

// trimEdits lets the oldest edits of d go, which tx locked.
func (s *Service) trimEdits(ctx context.Context, tx Store, d Document) error {
	over, err := tx.EditsOver(ctx, d.ID, maxEdits, maxEditBytes)
	if err != nil {
		return err
	}
	_, err = s.removeEdits(ctx, tx, d, over)
	return err
}

// swept is unlessHeld's answer to a sweep, for which a kept document is
// one it passes over.
func swept(did bool, err error) (bool, error) {
	if errors.Is(err, ErrKept) {
		return false, nil
	}
	return did, err
}

// removeWhole deletes the document for good with its message and thread
// while due says so, and reports whether it did.
func (s *Service) removeWhole(ctx context.Context, id uuid.UUID, due func(Document) bool) (bool, error) {
	return swept(s.unlessHeld(ctx, id, func(ctx context.Context, tx Store, d Document) error {
		if !due(d) {
			return errSkip
		}
		if err := tx.Delete(ctx, id); err != nil {
			return err
		}
		// Chat asks the holds again with the thread locked: a reply they
		// cover may have come since.
		free, err := s.records.RemoveThread(ctx, d.MessageID)
		if err != nil {
			return err
		}
		if !free {
			return ErrKept
		}
		return tx.Emit(ctx, d.event(Deleted))
	}))
}

// EraseVisitor removes, for a demo visitor's erasure, the documents whose
// message is among messages, which chat's erasure removes, and those of the
// channels the visitor created, whoever wrote in them, and the comments of
// the messages that go. A document a hold keeps stays whole. It runs before
// chat removes the messages but those Among names. It checks no caller;
// compliance does.
func (s *Service) EraseVisitor(ctx context.Context, messages, channels []uuid.UUID) error {
	var errs []error
	for batch := range slices.Chunk(messages, sweepPage) {
		ds, err := s.store.OfMessages(ctx, batch)
		if err != nil {
			return err
		}
		errs = append(errs, s.removeAll(ctx, ds), s.eraseComments(ctx, batch))
	}
	for _, channel := range channels {
		errs = append(errs, s.eraseChannel(ctx, channel))
	}
	return errors.Join(errs...)
}

// eraseComments drops the comments these messages are on documents no hold
// keeps.
func (s *Service) eraseComments(ctx context.Context, messages []uuid.UUID) error {
	comments, err := s.store.CommentsAmong(ctx, messages)
	if err != nil {
		return err
	}
	of := map[uuid.UUID][]uuid.UUID{}
	for _, c := range comments {
		of[c.DocumentID] = append(of[c.DocumentID], c.MessageID)
	}
	var errs []error
	for id, gone := range of {
		_, err := swept(s.unlessHeld(ctx, id, func(ctx context.Context, tx Store, _ Document) error { return tx.DeleteComments(ctx, gone) }))
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// eraseChannel removes every document of a conversation no hold keeps.
func (s *Service) eraseChannel(ctx context.Context, channel uuid.UUID) error {
	var errs []error
	for before := (uuid.UUID{}); ; {
		ds, err := s.store.Of(ctx, channel, before, sweepPage)
		errs = append(errs, err, s.removeAll(ctx, ds))
		if err != nil || len(ds) < sweepPage {
			return errors.Join(errs...)
		}
		before = ds[len(ds)-1].ID
	}
}

func (s *Service) removeAll(ctx context.Context, ds []Document) error {
	var errs []error
	for _, d := range ds {
		_, err := s.removeWhole(ctx, d.ID, func(Document) bool { return true })
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// Among implements chat.Attached: retention leaves the messages of
// documents that are there to Expire, and a visitor's erasure also the
// comments EraseVisitor left, on documents a hold keeps.
func (s *Service) Among(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	ds, err := s.store.OfMessages(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := messagesOf(ds)
	comments, err := s.store.CommentsAmong(ctx, ids)
	for _, c := range comments {
		out = append(out, c.MessageID)
	}
	return out, err
}

// WithDemo is demo mode (DEMO_MODE), where identity deletes an erased
// visitor's row, so ForgetErased looks for ids it no longer knows.
func WithDemo() Option { return func(s *Service) { s.demo = true } }

// ForgetErased finishes the erasures a legal hold held back: once no hold
// keeps a document, the names of erased accounts go
// (identity.ErasedSweep). It checks no caller; compliance does.
func (s *Service) ForgetErased(ctx context.Context, people identity.Erasures) error {
	sweep := identity.ErasedSweep{Erasures: people, Named: s.store.NamedPeople, Demo: s.demo}
	_, err := sweep.Forget(ctx, func(ctx context.Context, gone []uuid.UUID) (int, error) {
		_, err := s.forget(ctx, gone)
		return 0, err
	})
	return err
}

// forget makes the documents, commits, versions and the policy name people
// no more, but for the documents a hold keeps, and returns how many of
// those still name one of them.
func (s *Service) forget(ctx context.Context, people []uuid.UUID) (int, error) {
	kept := 0
	for after := (uuid.UUID{}); ; {
		page, err := s.store.NamingAfter(ctx, people, after, sweepPage)
		if err != nil {
			return kept, err
		}
		for _, id := range page {
			held, err := s.forgetIn(ctx, id, people)
			if err != nil {
				return kept, err
			}
			if held {
				kept++
			}
		}
		if len(page) < sweepPage {
			return kept, s.store.ForgetSetters(ctx, people)
		}
		after = page[len(page)-1]
	}
}

// forgetIn is forget for one document; true when a hold keeps it.
func (s *Service) forgetIn(ctx context.Context, id uuid.UUID, people []uuid.UUID) (bool, error) {
	_, err := s.unlessHeld(ctx, id, func(ctx context.Context, tx Store, _ Document) error { return tx.ForgetPeople(ctx, id, people) })
	if errors.Is(err, ErrKept) {
		return true, nil
	}
	return false, err
}
