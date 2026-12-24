// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Filler is a workflow that fills a data set.
type Filler struct {
	WorkflowID uuid.UUID
	// AgreedBy is the owner who agreed to the readers. While it is not the
	// workflow's owner, the workflow is detached: its writes are refused.
	AgreedBy uuid.UUID
	// AttachedAt is since when they agree without a break; zero while the
	// workflow is detached.
	AttachedAt time.Time
	// Accepted is the fingerprint of the columns a person accepted for a
	// workflow that proposes.
	Accepted string
	// AcceptedID is the write they accepted, AcceptedDigest its rows as they
	// saw them (digestOf): that write is let through with no others.
	AcceptedID     uuid.UUID
	AcceptedDigest string
	Pending        *Pending
	// Rejected is the write last not accepted (ReasonRejected).
	Rejected uuid.UUID
}

// Workflows is what the module needs of the workflows module, which
// needs this one and so sets it late (UseWorkflows).
type Workflows interface {
	// OwnerOf is the owner of a workflow, whose rights its steps act with;
	// zero for none. It checks no caller.
	OwnerOf(ctx context.Context, workflowID uuid.UUID) (uuid.UUID, error)
	// NameOf is the name of a workflow the caller may read, else empty.
	NameOf(ctx context.Context, workflowID uuid.UUID) (string, error)
	// Waits reports whether an open run's step with this effect id still
	// waits; it checks no caller.
	Waits(ctx context.Context, effectID uuid.UUID) (bool, error)
	// WriteDecided wakes the step with this effect id: a person decided on
	// its first write.
	WriteDecided(ctx context.Context, effectID uuid.UUID) error
}

// fillings are the workflows that fill a data set as its reader sees them:
// of a detached one also who may agree and, where the caller may read the
// workflow, its name.
func (s *Service) fillings(ctx context.Context, fillers []Filler) ([]Filling, error) {
	out := make([]Filling, len(fillers))
	for i, f := range fillers {
		out[i] = Filling{Filler: f, Owner: f.AgreedBy}
		if f.AgreedBy != (uuid.UUID{}) || s.workflows == nil {
			continue
		}
		owner, err := s.workflows.OwnerOf(ctx, f.WorkflowID)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		name, err := s.workflows.NameOf(ctx, f.WorkflowID)
		if err != nil {
			return nil, err
		}
		out[i].Owner, out[i].Name = owner, name
	}
	return out, nil
}

// UseWorkflows sets the workflows that fill data sets.
func (s *Service) UseWorkflows(w Workflows) { s.workflows = w }

// CheckFill checks, before a workflow of the caller is saved, that it can
// fill the columns of a data set: they may post there and read its rows.
func (s *Service) CheckFill(ctx context.Context, id uuid.UUID, columns []string) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	d, err := s.fillable(ctx, p, id)
	if err != nil {
		return err
	}
	for _, name := range columns {
		if !slices.ContainsFunc(d.Columns, func(c Column) bool { return c.Name == name }) {
			return fmt.Errorf("%w: the data set has no column %.64q", ErrInvalidInput, name)
		}
	}
	if d.Key != "" && !slices.Contains(columns, d.Key) {
		return fmt.Errorf("%w: the key column %s is empty", ErrInvalidInput, d.Key)
	}
	return nil
}

// Connect makes a workflow the caller saved as its owner fill exactly the
// data sets ids, in the caller's transaction if there is one. Saving it
// connects it to their readers as they are now; one that was detached
// stays so until Reattach, and one of another owner becomes so.
func (s *Service) Connect(ctx context.Context, workflowID uuid.UUID, ids []uuid.UUID) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	return s.refill(ctx, workflowID, p.UserID, ids)
}

// Disconnect ends what a deleted workflow filled. It checks no caller.
func (s *Service) Disconnect(ctx context.Context, workflowID uuid.UUID) error {
	return s.refill(ctx, workflowID, uuid.UUID{}, nil)
}

func (s *Service) refill(ctx context.Context, workflowID, owner uuid.UUID, ids []uuid.UUID) error {
	before, err := s.store.FilledBy(ctx, workflowID)
	if err != nil {
		return err
	}
	ids = sorted(ids)
	touched := sorted(slices.Concat(before, ids))
	if len(touched) == 0 {
		return nil
	}
	return s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.LockHolds(ctx); err != nil {
			return err
		}
		events, err := s.release(ctx, tx, workflowID, touched, func(id uuid.UUID, f Filler) bool {
			return f.AgreedBy == owner && slices.Contains(ids, id)
		})
		if err != nil {
			return err
		}
		if err := tx.Connect(ctx, workflowID, owner, ids, s.now()); err != nil {
			return err
		}
		return emitAll(ctx, tx, events)
	})
}

// release locks those of the data sets ids that are there, and takes back
// what the workflow's run left waiting where keeps does not say it stays.
// It returns what to tell of them.
func (s *Service) release(
	ctx context.Context, tx Store, workflowID uuid.UUID, ids []uuid.UUID, keeps func(id uuid.UUID, f Filler) bool,
) ([]Event, error) {
	var events []Event
	for _, id := range ids {
		d, err := tx.Lock(ctx, id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		events = append(events, d.event())
		f, _, err := tx.Filler(ctx, id, workflowID)
		if err != nil {
			return nil, err
		}
		if keeps(id, f) {
			continue
		}
		asked, err := s.takeBack(ctx, tx, d, f)
		if err != nil {
			return nil, err
		}
		if asked {
			events = append(events, Event{ChannelID: d.ChannelID})
		}
	}
	return events, nil
}

func emitAll(ctx context.Context, tx Store, events []Event) error {
	for _, e := range events {
		if err := tx.Emit(ctx, e); err != nil {
			return err
		}
	}
	return nil
}

// Reattach is the caller's agreement, as the owner of a workflow that was
// detached, to the readers the data set has at version.
func (s *Service) Reattach(ctx context.Context, id, workflowID uuid.UUID, version int) (View, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return View{}, err
	}
	d, err := s.fillable(ctx, p, id)
	if err != nil {
		return View{}, err
	}
	if d.Version != version {
		return View{}, ErrStale
	}
	if s.workflows == nil {
		return View{}, ErrNotFound
	}
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		now, err := tx.Lock(ctx, id)
		if err != nil {
			return err
		}
		if now.Version != version {
			return ErrStale
		}
		// A new owner of the workflow is stored with Connect, which locks the
		// filler too: the owner read under that lock is the one until this
		// commits, or Connect detaches the workflow afterwards.
		_, found, err := tx.Filler(ctx, id, workflowID)
		if err != nil {
			return err
		}
		if !found {
			return ErrNotFound
		}
		owner, err := s.workflows.OwnerOf(ctx, workflowID)
		if err != nil {
			return err
		}
		if owner != p.UserID {
			return fmt.Errorf("%w: only the workflow's owner agrees to who reads what it writes", ErrForbidden)
		}
		if _, err := tx.Attach(ctx, id, workflowID, p.UserID, s.now()); err != nil {
			return err
		}
		return tx.Emit(ctx, d.event())
	})
	if err != nil {
		return View{}, err
	}
	return s.Get(ctx, id)
}

// ReadsRuns is since when the caller may read what a workflow's runs write
// into the data sets ids, whose history shows it; false for never. What a
// run read while the workflow's owner had not agreed to the readers stays
// hidden, also once they agree, once another owns the workflow, or once it
// no longer fills the set. More people reading a data set does not show
// them what was written before, there neither; of one that is gone nobody
// knows who might read it. A key limited to other channels, and who does
// not read the data set's channel, reads none of it; one of AudienceOwn
// shares nothing.
func (s *Service) ReadsRuns(ctx context.Context, workflowID uuid.UUID, ids []uuid.UUID) (time.Time, bool, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return time.Time{}, false, err
	}
	since, agreed, err := s.agreedSince(ctx, workflowID, ids)
	if err != nil || !agreed {
		return time.Time{}, false, err
	}
	for _, id := range ids {
		d, _, err := s.inChannel(ctx, id)
		if errors.Is(err, ErrNotFound) || errors.Is(err, chat.ErrConflict) {
			return time.Time{}, false, nil
		}
		if err != nil || d.Audience == AudienceOwn {
			return time.Time{}, false, err
		}
		if ok, err := s.chosen(ctx, p.UserID, d); err != nil || !ok {
			return time.Time{}, false, err
		}
		since = later(since, d.WidenedAt)
	}
	return since, true, nil
}

// PlaceReadsRuns is ReadsRuns for everyone who reads a channel, whoever
// joins it later and guests included: only its own data sets that everyone
// there reads. It checks no caller.
func (s *Service) PlaceReadsRuns(ctx context.Context, workflowID uuid.UUID, ids []uuid.UUID, channelID uuid.UUID) (time.Time, bool, error) {
	since, agreed, err := s.agreedSince(ctx, workflowID, ids)
	if err != nil || !agreed {
		return time.Time{}, false, err
	}
	for _, id := range ids {
		d, err := s.store.DataSet(ctx, id)
		if errors.Is(err, ErrNotFound) {
			return time.Time{}, false, nil
		}
		if err != nil || d.Audience != AudienceChannel || d.ChannelID != channelID {
			return time.Time{}, false, err
		}
		since = later(since, d.WidenedAt)
	}
	return since, true, nil
}

// agreedSince is since when the workflow's owner agreed to the readers of
// each of the data sets ids without a break; false while they have not.
func (s *Service) agreedSince(ctx context.Context, workflowID uuid.UUID, ids []uuid.UUID) (time.Time, bool, error) {
	if len(ids) == 0 {
		return time.Time{}, true, nil
	}
	if s.workflows == nil {
		return time.Time{}, false, nil
	}
	owner, err := s.workflows.OwnerOf(ctx, workflowID)
	if errors.Is(err, ErrNotFound) || err == nil && owner == (uuid.UUID{}) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	fillers, err := s.store.Fillers(ctx, ids)
	if err != nil {
		return time.Time{}, false, err
	}
	var since time.Time
	for _, id := range ids {
		i := slices.IndexFunc(fillers[id], func(f Filler) bool { return f.WorkflowID == workflowID && f.AgreedBy == owner })
		if i < 0 {
			return time.Time{}, false, nil
		}
		since = later(since, fillers[id][i].AttachedAt)
	}
	return since, true, nil
}

func later(a, b time.Time) time.Time {
	if a.Before(b) {
		return b
	}
	return a
}
