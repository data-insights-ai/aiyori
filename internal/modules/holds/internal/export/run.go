// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export

import (
	"context"
	"encoding/hex"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/holds"
)

const (
	// Budget is how long a step writes before it saves how far it is; it
	// ends the part it writes (EventsPerFile, partBytes) first.
	Budget = 2 * time.Minute
	// MaxFailures is how often in a row a step may fail before the export
	// does; a step that saved its work starts the count again.
	MaxFailures = 10
	// StalledAfter is how long an export without a saved step waits until
	// the sweep queues its job again (Resume).
	StalledAfter = 15 * time.Minute
)

// errMoved is a step whose export ended or went on without it.
var errMoved = errors.New("holds/export: the export changed while a step wrote it")

// Run writes a step of an export (the job) and says whether there is
// another. The zip goes into the blob store in parts while it is written.
// A step that fails is run again from the last one saved; MaxFailures in a
// row fail the export and leave no file.
func (s *Service) Run(ctx context.Context, id uuid.UUID) (again bool, err error) {
	e, err := s.start(ctx, id)
	if err != nil || e.State != StateRunning {
		return false, err // ended already: nothing to do
	}
	again, err = s.step(ctx, e)
	if err == nil || errors.Is(err, errMoved) {
		return again, err
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return false, err // the api stops: no failure of the export's
	}
	return false, errors.Join(err, s.failed(context.WithoutCancel(ctx), id))
}

// start marks a queued export running and returns it.
func (s *Service) start(ctx context.Context, id uuid.UUID) (Export, error) {
	var e Export
	err := s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		var err error
		if e, err = tx.ExportForUpdate(ctx, id); err != nil || e.State != StateQueued {
			return err
		}
		e.State, e.ProgressedAt = StateRunning, s.p.Now()
		return tx.SaveExport(ctx, e)
	})
	return e, err
}

// step writes for the budget, then ends the export or saves how far it is.
func (s *Service) step(ctx context.Context, e Export) (again bool, err error) {
	x, err := s.open(ctx, e)
	if err != nil {
		return false, err
	}
	for until := s.p.Now().Add(s.p.Budget); ; {
		done, err := x.next()
		if err != nil {
			return false, err
		}
		if done {
			return false, s.end(ctx, e, x)
		}
		if !s.p.Now().Before(until) {
			break
		}
	}
	parts, err := s.save(ctx, e.ID, x, e.Steps+1)
	if err != nil {
		return false, err
	}
	return true, s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		cur, err := s.current(ctx, tx, e)
		if err != nil {
			return err
		}
		cur.Steps, cur.Parts, cur.Failures, cur.ProgressedAt = e.Steps+1, parts, 0, s.p.Now()
		return tx.SaveExport(ctx, cur)
	})
}

// open is the writer that goes on where the last saved step ended.
func (s *Service) open(ctx context.Context, e Export) (*writer, error) {
	if e.Steps > 0 {
		return s.resume(ctx, e)
	}
	h, err := s.p.Store.Hold(ctx, e.HoldID)
	if err != nil {
		return nil, err
	}
	return s.begin(ctx, requestOf(e, h, s.p.Now())), nil
}

// current locks e, which must be as the step read it.
func (s *Service) current(ctx context.Context, tx Store, e Export) (Export, error) {
	cur, err := tx.ExportForUpdate(ctx, e.ID)
	if err == nil && (cur.State != StateRunning || cur.Steps != e.Steps) {
		err = errMoved
	}
	return cur, err
}

// end signs the export, ends its file and makes it ready.
func (s *Service) end(ctx context.Context, e Export, x *writer) error {
	if err := x.sign(s.p.Signer); err != nil {
		return err
	}
	directory, err := x.zip.endStep()
	if err != nil {
		return err
	}
	// Every file of the manifest is an entry, and so are it and its signature.
	if err := x.zip.end(append(x.directory, directory...), len(x.files)+2); err != nil {
		return err
	}
	err = s.changed(ctx, e.HoldID, func(ctx context.Context, tx Store) error {
		cur, err := s.current(ctx, tx, e)
		if err != nil {
			return err
		}
		cur.State, cur.FinishedAt, cur.KeyID, cur.Summary = StateReady, s.p.Now(), s.p.Signer.KeyID(), x.head.Summary
		cur.Size, cur.Parts, cur.SHA256 = x.zip.size, x.zip.out.Parts(), hex.EncodeToString(x.zip.sum.Sum(nil))
		e = cur
		return tx.SaveExport(ctx, cur)
	})
	if err != nil {
		return err
	}
	s.auditEnd(ctx, e)
	return s.deleteProgress(ctx, e)
}

// failed counts a failed step; the last of MaxFailures in a row fails the
// export and removes its file.
func (s *Service) failed(ctx context.Context, id uuid.UUID) error {
	var e Export
	err := s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		var err error
		if e, err = tx.ExportForUpdate(ctx, id); err != nil || e.State != StateRunning {
			return err
		}
		e.Failures++
		return tx.SaveExport(ctx, e)
	})
	if err != nil || e.State != StateRunning || e.Failures < MaxFailures {
		return err
	}
	e.State, e.Failure, e.FinishedAt, e.KeyID = StateFailed, "write", s.p.Now(), s.p.Signer.KeyID()
	e.Parts = max(e.Parts, 1) // brings it back (Stale) when the deletion below fails
	if err := s.changed(ctx, e.HoldID, func(ctx context.Context, tx Store) error { return tx.SaveExport(ctx, e) }); err != nil {
		return err
	}
	s.auditEnd(ctx, e)
	return s.dropParts(ctx, e)
}

// Resume queues the jobs of the exports that have not saved a step for
// StalledAfter: their api stopped without ending the job. One whose job
// still waits or runs is not queued twice. It checks no caller; the
// retention sweep runs it.
func (s *Service) Resume(ctx context.Context, now time.Time) error {
	stalled, err := s.p.Store.Stalled(ctx, now.Add(-StalledAfter))
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range stalled {
		errs = append(errs, s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error { return tx.Enqueue(ctx, id) }))
	}
	return errors.Join(errs...)
}

func requestOf(e Export, h holds.Hold, now time.Time) Request {
	r := Request{ExportID: e.ID, CreatedAt: now, Hold: Hold{
		ID: h.ID, Matter: h.Matter, Description: h.Description, Channels: h.Channels, From: h.From, To: h.To, CreatedAt: h.CreatedAt, ReleasedAt: h.ReleasedAt,
	}}
	for _, c := range h.Custodians {
		r.Hold.Custodians = append(r.Hold.Custodians, Person{ID: c.PersonID, Name: c.Name, Email: c.Email, Kind: "person"})
	}
	return r
}
