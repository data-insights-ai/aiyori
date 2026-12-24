// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets

// What a workflow's run writes, and that it failed to.

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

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
		err = errors.Join(err, s.fail(ctx, in.DataSetID, reason, s.now()))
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
			out.Waits, err = s.propose(ctx, tx, d, f, rows, columnsOf(in.Rows), in.EffectID)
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
	// ErrNotFound: the owner no longer reads the data set's channel.
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrForbidden), errors.Is(err, ErrConflict), errors.Is(err, chat.ErrForbidden),
		errors.Is(err, chat.ErrNotFound), errors.Is(err, chat.ErrArchived):
		return ReasonNotAllowed
	}
	return ""
}

// fail keeps why a write came to nothing, unless something else was
// written or failed after since.
func (s *Service) fail(ctx context.Context, id uuid.UUID, reason Reason, since time.Time) error {
	return s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		d, err := tx.Lock(ctx, id)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if d.WrittenAt.After(since) || d.Failure.At.After(since) {
			return nil
		}
		if err := tx.MarkFailed(ctx, id, Failure{At: s.now(), Reason: reason}); err != nil {
			return err
		}
		return tx.Emit(ctx, d.event())
	})
}

// RunFailed keeps, on the data sets a workflow fills, that its run which
// began at began failed before it wrote. One written since keeps what it
// has, one whose write was refused its reason, a detached one its own. It
// checks no caller.
func (s *Service) RunFailed(ctx context.Context, workflowID uuid.UUID, began time.Time) error {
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
		if err := s.fail(ctx, id, ReasonFailed, began); err != nil {
			return err
		}
	}
	return nil
}
