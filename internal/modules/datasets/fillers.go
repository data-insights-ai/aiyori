// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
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
	// Accepted is the fingerprint of the columns a person accepted for a
	// workflow that proposes.
	Accepted string
	Pending  *Pending
	// Rejected is the write a person rejected last.
	Rejected uuid.UUID
}

// Pending is a workflow's first write, which waits for a person.
type Pending struct {
	// ID is the step's effect id, by which its run is woken.
	ID      uuid.UUID
	Cells   Cells
	Columns string
	By      uuid.UUID
	At      time.Time
}

// Waiting is a Pending with where it writes.
type Waiting struct {
	Pending
	WorkflowID, DataSetID, ChannelID uuid.UUID
	Name                             string
}

// Workflows is what the module needs of the workflows module, which
// needs this one and so sets it late (UseWorkflows).
type Workflows interface {
	// OwnerOf is the owner of a workflow, whose rights its steps act with;
	// zero for none. It checks no caller.
	OwnerOf(ctx context.Context, workflowID uuid.UUID) (uuid.UUID, error)
	// WriteDecided wakes the step with this effect id: a person decided on
	// its first write.
	WriteDecided(ctx context.Context, effectID uuid.UUID) error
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
// data sets ids. Saving it connects it to their readers as they are now;
// one that was detached stays so until Reattach.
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
		if err := tx.Connect(ctx, workflowID, owner, ids); err != nil {
			return err
		}
		for _, id := range touched {
			d, err := tx.DataSet(ctx, id)
			if errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if err := tx.Emit(ctx, d.event()); err != nil {
				return err
			}
		}
		return nil
	})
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
	owner, err := s.workflows.OwnerOf(ctx, workflowID)
	if err != nil {
		return View{}, err
	}
	if owner != p.UserID {
		return View{}, fmt.Errorf("%w: only the workflow's owner agrees to who reads what it writes", ErrForbidden)
	}
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		now, err := tx.Lock(ctx, id)
		if err != nil {
			return err
		}
		if now.Version != version {
			return ErrStale
		}
		found, err := tx.Attach(ctx, id, workflowID, p.UserID)
		if err != nil {
			return err
		}
		if !found {
			return ErrNotFound
		}
		return tx.Emit(ctx, d.event())
	})
	if err != nil {
		return View{}, err
	}
	return s.Get(ctx, id)
}

// Fill is a write of a workflow's step, done as the workflow's owner in
// the context.
type Fill struct {
	DataSetID, WorkflowID uuid.UUID
	// EffectID is the step's: a step done twice writes once.
	EffectID uuid.UUID
	Rows     []map[string]any
	// Propose says the workflow's changes wait for a person.
	Propose bool
}

// Filled is what a Fill did.
type Filled struct {
	Rows int
	// Waits says it waits for a person's yes (Decide), and wrote nothing.
	Waits bool
}

// Fill writes what a workflow's step gives into a data set, with the
// rights of the workflow's owner now. A detached workflow writes nothing.
// What refuses it is kept as the data set's failure.
func (s *Service) Fill(ctx context.Context, in Fill) (Filled, error) {
	out, err := s.fill(ctx, in)
	if reason := reasonOf(err); reason != "" {
		err = errors.Join(err, s.fail(ctx, in.DataSetID, reason))
	}
	return out, err
}

func (s *Service) fill(ctx context.Context, in Fill) (Filled, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Filled{}, err
	}
	d, err := s.store.DataSet(ctx, in.DataSetID)
	if err != nil {
		return Filled{}, err
	}
	// Before the owner's rights: a detached workflow says so whatever else
	// its new owner may not do.
	if err := s.attached(ctx, p, d.ID, in.WorkflowID); err != nil {
		return Filled{}, err
	}
	if d, err = s.fillable(ctx, p, in.DataSetID); err != nil {
		return Filled{}, err
	}
	rows, err := d.rowsOf(in.Rows, Row{By: p.UserID, WorkflowID: in.WorkflowID, WrittenAt: s.now()})
	if err != nil {
		return Filled{}, err
	}
	// The first row's id is the step's, by which a step done again finds
	// what it wrote.
	rows[0].ID = in.EffectID
	propose := in.Propose
	if !propose {
		autonomy, err := s.chat.Autonomy(ctx, d.ChannelID)
		if err != nil {
			return Filled{}, err
		}
		propose = autonomy == identity.AutonomyPropose
	}
	out := Filled{Rows: len(rows)}
	err = s.write(ctx, d, rows, func(ctx context.Context, tx Store, d DataSet) (bool, error) {
		f, _, err := tx.Filler(ctx, d.ID, in.WorkflowID)
		if err != nil {
			return false, err
		}
		if f.AgreedBy != p.UserID {
			return false, ErrDetached
		}
		if done, err := tx.HasRow(ctx, in.EffectID); err != nil || done {
			return false, err
		}
		if propose {
			out.Waits, err = s.propose(ctx, tx, d, f, rows[0], columnsOf(in.Rows), in.EffectID)
			return !out.Waits, err
		}
		return true, nil
	})
	if err != nil || out.Waits {
		out.Rows = 0
	}
	return out, err
}

// attached is ErrDetached unless the workflow's owner p agreed to the
// data set's readers.
func (s *Service) attached(ctx context.Context, p identity.Principal, id, workflowID uuid.UUID) error {
	fillers, err := s.store.Fillers(ctx, []uuid.UUID{id})
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(fillers[id], func(f Filler) bool { return f.WorkflowID == workflowID && f.AgreedBy == p.UserID }) {
		return ErrDetached
	}
	return nil
}

// columnsOf is the fingerprint of what a step fills: a person's yes to
// its first write holds while these columns stay.
func columnsOf(rows []map[string]any) string {
	names := map[string]bool{}
	for _, r := range rows {
		for name := range r {
			names[name] = true
		}
	}
	return strings.Join(slices.Sorted(maps.Keys(names)), ",")
}

// propose reports whether the write waits for a person, keeping what they
// decide on. Another run's write that waits already is not replaced: its
// answer holds for this one too.
func (s *Service) propose(ctx context.Context, tx Store, d DataSet, f Filler, first Row, columns string, effect uuid.UUID) (bool, error) {
	if f.Accepted == columns {
		return false, nil
	}
	if f.Rejected == effect {
		return false, ErrRejected
	}
	if f.Pending != nil && f.Pending.Columns == columns {
		return true, nil
	}
	pending := &Pending{ID: effect, Cells: first.Cells, Columns: columns, By: first.By, At: first.WrittenAt}
	if err := tx.SetPending(ctx, d.ID, f.WorkflowID, pending); err != nil {
		return false, err
	}
	return true, tx.Emit(ctx, Event{ChannelID: d.ChannelID})
}

// dropPending takes back what waits for a data set whose readers change:
// it is asked anew once the workflow is attached again. It reports
// whether anything waited.
func dropPending(ctx context.Context, tx Store, d DataSet) (bool, error) {
	fillers, err := tx.Fillers(ctx, []uuid.UUID{d.ID})
	if err != nil {
		return false, err
	}
	dropped := false
	for _, f := range fillers[d.ID] {
		if f.Pending == nil {
			continue
		}
		if err := tx.SetPending(ctx, d.ID, f.WorkflowID, nil); err != nil {
			return false, err
		}
		dropped = true
	}
	return dropped, nil
}

// reasonOf is why a write was refused for good, "" for no refusal: an
// error that may pass is no failure of the workflow.
func reasonOf(err error) Reason {
	switch {
	case errors.Is(err, ErrDetached):
		return ReasonDetached
	case errors.Is(err, ErrInvalidInput):
		return ReasonInvalid
	case errors.Is(err, ErrTooMany):
		return ReasonLimit
	case errors.Is(err, ErrRejected):
		return ReasonRejected
	case errors.Is(err, ErrForbidden), errors.Is(err, ErrConflict), errors.Is(err, chat.ErrForbidden), errors.Is(err, chat.ErrNotFound),
		errors.Is(err, chat.ErrArchived):
		return ReasonNotAllowed
	}
	return ""
}

func (s *Service) fail(ctx context.Context, id uuid.UUID, reason Reason) error {
	return s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		d, err := tx.Lock(ctx, id)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := tx.MarkFailed(ctx, id, Failure{At: s.now(), Reason: reason}); err != nil {
			return err
		}
		return tx.Emit(ctx, d.event())
	})
}

// RunFailed keeps, on the data sets a workflow fills, that its run failed
// before it wrote. A detached one keeps its own reason. It checks no caller.
func (s *Service) RunFailed(ctx context.Context, workflowID uuid.UUID) error {
	ids, err := s.store.FilledBy(ctx, workflowID)
	if err != nil {
		return err
	}
	fillers, err := s.store.Fillers(ctx, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		detached := slices.ContainsFunc(fillers[id], func(f Filler) bool { return f.WorkflowID == workflowID && f.AgreedBy == uuid.UUID{} })
		if detached {
			continue
		}
		if err := s.fail(ctx, id, ReasonFailed); err != nil {
			return err
		}
	}
	return nil
}

// ReadsRun reports whether the caller may read what a run that began at
// began wrote into the data sets ids: the history of a workflow's runs
// shows it. More people reading a data set does not show them what was
// written before, there neither; of one that is gone nobody knows who
// might read it.
func (s *Service) ReadsRun(ctx context.Context, ids []uuid.UUID, began time.Time) (bool, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return false, err
	}
	for _, id := range ids {
		d, err := s.store.DataSet(ctx, id)
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if began.Before(d.WidenedAt) {
			return false, nil
		}
		ok, err := s.chosen(ctx, p.UserID, d)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}
