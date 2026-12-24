// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets

// A workflow's first write while it waits for a person; proposals.go has
// what they decide.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
	"uuid"
)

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
// that is deleted. It reports whether anything waited.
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
