// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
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

// Pending is a workflow's first write, which waits for a person.
type Pending struct {
	// ID is the step's effect id, by which its run is woken.
	ID uuid.UUID
	// Rows are all it writes, Count how many: a list holds the first
	// PreviewRows alone (Store.Pending), a data set's fillers neither.
	Rows    []Cells
	Count   int
	Digest  string
	Columns string
	By      uuid.UUID
	At      time.Time
}

// PreviewRows is how many rows of each write a list of those that wait
// holds.
const PreviewRows = 10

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
	// Waits reports whether an open run's step with this effect id still
	// waits; it checks no caller.
	Waits(ctx context.Context, effectID uuid.UUID) (bool, error)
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
		var events []Event
		for _, id := range touched {
			d, err := tx.Lock(ctx, id)
			if errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			events = append(events, d.event())
			f, _, err := tx.Filler(ctx, id, workflowID)
			if err != nil {
				return err
			}
			if f.AgreedBy == owner && slices.Contains(ids, id) {
				continue
			}
			asked, err := s.takeBack(ctx, tx, d, f)
			if err != nil {
				return err
			}
			if asked {
				events = append(events, Event{ChannelID: d.ChannelID})
			}
		}
		if err := tx.Connect(ctx, workflowID, owner, ids, s.now()); err != nil {
			return err
		}
		for _, e := range events {
			if err := tx.Emit(ctx, e); err != nil {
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

// propose reports whether the write waits for a person, keeping what they
// decide on. Another run's write that waits already is not replaced: its
// answer holds for this one too. The write a person accepted goes through
// only with the rows they saw.
func (s *Service) propose(ctx context.Context, tx Store, d DataSet, f Filler, rows []Row, columns string, effect uuid.UUID) (bool, error) {
	cells := make([]Cells, len(rows))
	for i, r := range rows {
		cells[i] = r.Cells
	}
	digest, err := digestOf(cells)
	if err != nil {
		return false, err
	}
	if f.AcceptedID == effect {
		if f.AcceptedDigest != digest {
			return false, fmt.Errorf("%w: the rows are not those a person accepted", ErrInvalidInput)
		}
		return false, nil
	}
	if f.Accepted == columns {
		return false, nil
	}
	if f.Rejected == effect {
		return false, ErrRejected
	}
	if f.Pending != nil && f.Pending.Columns == columns {
		if waits, err := s.waits(ctx, f.Pending.ID); err != nil || waits {
			return waits, err
		}
	}
	if _, err := s.takeBack(ctx, tx, d, f); err != nil {
		return false, err
	}
	pending := &Pending{
		ID: effect, Rows: cells, Count: len(cells), Digest: digest, Columns: columns, By: rows[0].By, At: rows[0].WrittenAt,
	}
	if err := tx.SetPending(ctx, d.ID, f.WorkflowID, pending); err != nil {
		return false, err
	}
	return true, tx.Emit(ctx, Event{ChannelID: d.ChannelID})
}

// waits reports whether a run still waits with the write id.
func (s *Service) waits(ctx context.Context, id uuid.UUID) (bool, error) {
	if s.workflows == nil {
		return true, nil
	}
	return s.workflows.Waits(ctx, id)
}

// Withdraw takes back the first write that waits under a step's effect id:
// its run ended without it, so nobody accepts it any more. It checks no
// caller.
func (s *Service) Withdraw(ctx context.Context, effectID uuid.UUID) error {
	w, err := s.store.PendingByID(ctx, effectID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		d, f, err := s.lockWaiting(ctx, tx, w)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := s.takeBack(ctx, tx, d, f); err != nil {
			return err
		}
		return tx.Emit(ctx, Event{ChannelID: w.ChannelID})
	})
}

// lockWaiting locks a write that waits, with the holds and its data set;
// ErrNotFound when it waits no more.
func (s *Service) lockWaiting(ctx context.Context, tx Store, w Waiting) (DataSet, Filler, error) {
	if err := tx.LockHolds(ctx); err != nil {
		return DataSet{}, Filler{}, err
	}
	d, err := tx.Lock(ctx, w.DataSetID)
	if err != nil {
		return DataSet{}, Filler{}, err
	}
	f, _, err := tx.Filler(ctx, d.ID, w.WorkflowID)
	if err == nil && (f.Pending == nil || f.Pending.ID != w.ID) {
		err = ErrNotFound
	}
	return d, f, err
}

// takeBack ends the write of a locked filler that waits, keeping its rows
// for a legal hold that covers them; the caller took the holds' lock. It
// reports whether any waited.
func (s *Service) takeBack(ctx context.Context, tx Store, d DataSet, f Filler) (bool, error) {
	if f.Pending == nil {
		return false, nil
	}
	if err := s.keepWaiting(ctx, tx, d, f); err != nil {
		return false, err
	}
	return true, tx.SetPending(ctx, d.ID, f.WorkflowID, nil)
}

// keepWaiting copies the rows that wait, as rows that went, if a hold
// covers them.
func (s *Service) keepWaiting(ctx context.Context, tx Store, d DataSet, f Filler) error {
	rows := make([]Row, len(f.Pending.Rows))
	for i, cells := range f.Pending.Rows {
		rows[i] = Row{ID: uuid.NewV7(), DataSetID: d.ID, Cells: cells, By: f.Pending.By, WorkflowID: f.WorkflowID, WrittenAt: f.Pending.At}
	}
	return s.keep(ctx, tx, d, rows)
}

// digestOf names rows by all they hold.
func digestOf(rows []Cells) (string, error) {
	b, err := json.Marshal(rows, json.Deterministic(true))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// dropPending takes back what waits for a locked data set whose readers
// change, where it is asked anew once the workflow is attached again, or
// that is deleted. It reports
// whether anything waited.
func (s *Service) dropPending(ctx context.Context, tx Store, d DataSet) (bool, error) {
	fillers, err := tx.Fillers(ctx, []uuid.UUID{d.ID})
	if err != nil {
		return false, err
	}
	dropped := false
	for _, f := range fillers[d.ID] {
		if f.Pending == nil {
			continue
		}
		// The list has no rows.
		whole, _, err := tx.Filler(ctx, d.ID, f.WorkflowID)
		if err != nil {
			return false, err
		}
		took, err := s.takeBack(ctx, tx, d, whole)
		if err != nil {
			return false, err
		}
		dropped = dropped || took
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

// ReadsRun reports whether the caller may read what a workflow's run that
// began at began wrote into the data sets ids: the history of its runs
// shows it. What a run read while the workflow's owner had not agreed to
// the readers stays hidden, also once they agree, once another owns the
// workflow, or once it no longer fills the set. More people reading a data
// set does not show them what was written before, there neither; of one
// that is gone nobody knows who might read it. A key limited to other channels, and who does not read
// the data set's channel, reads none of it; one of AudienceOwn shares
// nothing.
func (s *Service) ReadsRun(ctx context.Context, workflowID uuid.UUID, ids []uuid.UUID, began time.Time) (bool, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return false, err
	}
	if len(ids) == 0 {
		return true, nil
	}
	if s.workflows == nil {
		return false, nil
	}
	owner, err := s.workflows.OwnerOf(ctx, workflowID)
	if errors.Is(err, ErrNotFound) || err == nil && owner == (uuid.UUID{}) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	fillers, err := s.store.Fillers(ctx, ids)
	if err != nil {
		return false, err
	}
	for _, id := range ids {
		d, _, err := s.inChannel(ctx, id)
		if errors.Is(err, ErrNotFound) || errors.Is(err, chat.ErrConflict) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		attached := slices.ContainsFunc(fillers[id], func(f Filler) bool {
			return f.WorkflowID == workflowID && f.AgreedBy == owner && !began.Before(f.AttachedAt)
		})
		if !attached || d.Audience == AudienceOwn || began.Before(d.WidenedAt) {
			return false, nil
		}
		ok, err := s.chosen(ctx, p.UserID, d)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}
