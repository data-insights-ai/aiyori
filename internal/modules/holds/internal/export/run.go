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
	// StalledAfter is how long an export that began no step waits until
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
	if e.Failures > MaxFailures {
		return false, s.fail(ctx, e) // the last step died with its server
	}
	again, parts, err := s.step(ctx, e)
	if err == nil {
		return again, nil
	}
	return false, errors.Join(err, s.interrupted(context.WithoutCancel(ctx), e, parts, errors.Is(ctx.Err(), context.Canceled)))
}

// start begins a step of a queued or running export. The step counts as
// failed until it ends (Failures), so one that dies with its server does,
// and its time tells the sweep that the export is at work.
func (s *Service) start(ctx context.Context, id uuid.UUID) (Export, error) {
	var e Export
	err := s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		var err error
		if e, err = tx.ExportForUpdate(ctx, id); err != nil || !e.unfinished() {
			return err
		}
		e.State, e.ProgressedAt = StateRunning, s.p.Now()
		e.Failures++
		return tx.SaveExport(ctx, e)
	})
	return e, err
}

// step writes for the budget, then ends the export or saves how far it is.
// parts is how many parts of the file it may have stored.
func (s *Service) step(ctx context.Context, e Export) (again bool, parts int, err error) {
	x, err := s.open(ctx, e)
	if err != nil {
		return false, 0, err
	}
	again, err = s.write(ctx, e, x)
	return again, x.zip.out.Parts() + 1, err
}

func (s *Service) write(ctx context.Context, e Export, x *writer) (again bool, err error) {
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
	err = s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		cur, err := s.current(ctx, tx, e)
		if err != nil {
			return err
		}
		cur.Steps, cur.Parts, cur.Failures, cur.ProgressedAt = e.Steps+1, parts, 0, s.p.Now()
		return tx.SaveExport(ctx, cur)
	})
	return err == nil, err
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

// interrupted ends a step of e that saved nothing and may have stored
// parts parts. An export that is still at this step runs it again, or fails
// after the last try; a step the api stopped is no try. An export that
// ended meanwhile was deleted before the step stored its last objects, so
// they go here; the row names them first, for the sweep (Stale) to find
// them should this fail. One that went on in another job, or is ready, has
// its objects under the same keys and keeps them; what a downloaded one
// still holds goes with its download or, named in the row, by the sweep.
func (s *Service) interrupted(ctx context.Context, e Export, parts int, stopped bool) error {
	var cur Export
	err := s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		var err error
		if cur, err = tx.ExportForUpdate(ctx, e.ID); err != nil {
			return err
		}
		switch {
		case cur.State == StateReady || cur.State == StateRunning && cur.Steps != e.Steps:
			return nil
		case cur.State == StateRunning && stopped:
			cur.Failures--
		case cur.State != StateRunning:
			cur.Parts, cur.Steps = max(cur.Parts, parts), max(cur.Steps, e.Steps+1)
		}
		return tx.SaveExport(ctx, cur)
	})
	if err != nil {
		return err
	}
	switch cur.State {
	case StateRunning:
		if cur.Steps == e.Steps && cur.Failures >= MaxFailures {
			cur.Parts = max(cur.Parts, parts)
			err := s.fail(ctx, cur)
			if errors.Is(err, errMoved) { // ended just now, without these parts
				return s.interrupted(ctx, e, parts, stopped)
			}
			return err
		}
	case StateFailed, StateExpired:
		return s.dropParts(ctx, cur.ID)
	}
	return nil
}

// fail ends an export whose steps failed too often and removes its file.
func (s *Service) fail(ctx context.Context, e Export) error {
	err := s.changed(ctx, e.HoldID, func(ctx context.Context, tx Store) error {
		cur, err := s.current(ctx, tx, e)
		if err != nil {
			return err
		}
		cur.State, cur.Failure, cur.FinishedAt, cur.KeyID = StateFailed, "write", s.p.Now(), s.p.Signer.KeyID()
		cur.Parts = max(e.Parts, 1) // brings it back (Stale) when the deletion fails
		e = cur
		return tx.SaveExport(ctx, cur)
	})
	if err != nil {
		return err
	}
	s.auditEnd(ctx, e)
	return s.dropParts(ctx, e.ID)
}

// Resume queues the jobs of the exports that began or saved no step for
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
		errs = append(errs, s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
			cur, err := tx.ExportForUpdate(ctx, id)
			if err != nil || !cur.unfinished() || !cur.progressed().Before(now.Add(-StalledAfter)) {
				return err // moved since Stalled read it
			}
			return tx.Enqueue(ctx, id)
		}))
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
