// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/module/blobparts"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
)

// State is where an export is.
type State string

// The states of an export.
const (
	StateQueued     State = "queued"
	StateRunning    State = "running"
	StateReady      State = "ready"
	StateFailed     State = "failed"
	StateDownloaded State = "downloaded"
	// StateExpired is a ready export nobody downloaded in time (Keep).
	StateExpired State = "expired"
)

// Keep is how long a ready export waits for its download; one that
// began no step for that long is given up.
const Keep = 7 * 24 * time.Hour

// Export is one export of a hold.
type Export struct {
	ID, HoldID   uuid.UUID
	State        State
	Failure      string
	RequestedBy  uuid.UUID
	RequestedAt  time.Time
	FinishedAt   time.Time
	Size         int64
	Parts        int
	SHA256       string
	KeyID        string
	Summary      Summary
	DownloadedBy uuid.UUID
	DownloadedAt time.Time
	// Steps are the steps saved of a running export, Failures those begun
	// since the last and not ended well, ProgressedAt when it last began or
	// saved one (run.go).
	Steps, Failures int
	ProgressedAt    time.Time
}

// unfinished reports whether the export is still being written.
func (e Export) unfinished() bool { return e.State == StateQueued || e.State == StateRunning }

// progressed is when the export last began or saved a step, or was asked for.
func (e Export) progressed() time.Time {
	if e.ProgressedAt.IsZero() {
		return e.RequestedAt
	}
	return e.ProgressedAt
}

// Store keeps the exports in the schema holds.
type Store interface {
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	// Hold reads a hold; holds.ErrNotFound when there is none.
	Hold(ctx context.Context, id uuid.UUID) (holds.Hold, error)
	InsertExport(ctx context.Context, e Export) error
	// Export reads one; ExportForUpdate locks it, in InTx.
	Export(ctx context.Context, id uuid.UUID) (Export, error)
	ExportForUpdate(ctx context.Context, id uuid.UUID) (Export, error)
	ExportsOf(ctx context.Context, holdID uuid.UUID, limit int) ([]Export, error)
	SaveExport(ctx context.Context, e Export) error
	// Stale lists the exports ready since before t, those queued or
	// running that began or saved no step since, those downloaded then whose file is still there, and ended ones
	// whose file a failed deletion left.
	Stale(ctx context.Context, before time.Time) ([]Export, error)
	// Stalled lists the exports queued or running that began or
	// saved no step since before t.
	Stalled(ctx context.Context, before time.Time) ([]uuid.UUID, error)
	// Enqueue queues the job that writes an export; in InTx.
	Enqueue(ctx context.Context, id uuid.UUID) error
	// Changed tells the compliance accounts that a hold or its exports
	// changed (holds.EventUpdated); in InTx.
	Changed(ctx context.Context, holdID uuid.UUID, to []uuid.UUID) error
	// InsertStep stores a step of the hold with its reason; in InTx.
	InsertStep(ctx context.Context, st holds.Step) error
	// ForgetActor drops a person from the exports they asked for or
	// downloaded.
	ForgetActor(ctx context.Context, person uuid.UUID) error
}

// Recipients names who hears of a change: the compliance accounts.
type Recipients interface {
	ComplianceIDs(ctx context.Context) ([]uuid.UUID, error)
}

// Ports are what the part needs.
type Ports struct {
	Store  Store
	Source Source
	// Blobs is the api's encrypted blob store, which holds the exports.
	Blobs      blobparts.Blobs
	Signer     Signer
	Recipients Recipients
	Audit      holds.Audit
	Now        func() time.Time
	// Budget is how long a step writes; zero for Budget.
	Budget time.Duration
}

// Service is the export part.
type Service struct{ p Ports }

// NewService builds the part.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Budget == 0 {
		p.Budget = Budget
	}
	return &Service{p: p}
}

// Key is the public key that verifies the exports' manifests.
type Key struct {
	ID, Algorithm string
	// Raw is the 32 bytes of the Ed25519 key in base64; PEM its
	// SubjectPublicKeyInfo.
	Raw, PEM string
}

// Key returns the signing key's public half, for a compliance account.
func (s *Service) Key(ctx context.Context) (Key, error) {
	if _, err := holds.Caller(ctx); err != nil {
		return Key{}, err
	}
	return Key{ID: s.p.Signer.KeyID(), Algorithm: Algorithm, Raw: base64.StdEncoding.EncodeToString(s.p.Signer.Public()), PEM: s.p.Signer.PEM()}, nil
}

func partKey(id uuid.UUID) blobparts.Key {
	return func(i int) string { return fmt.Sprintf("holds/exports/%s/%06d", id, i) }
}

// Request queues an export of a hold, active or released.
func (s *Service) Request(ctx context.Context, holdID uuid.UUID, reason string) (Export, error) {
	p, err := holds.Caller(ctx)
	if err != nil {
		return Export{}, err
	}
	if err := holds.CheckReason(reason); err != nil {
		return Export{}, err
	}
	if _, err := s.p.Store.Hold(ctx, holdID); err != nil {
		return Export{}, err
	}
	e := Export{ID: uuid.NewV7(), HoldID: holdID, State: StateQueued, RequestedBy: p.UserID, RequestedAt: s.p.Now()}
	st := holds.Step{ID: uuid.NewV7(), HoldID: holdID, Action: holds.StepExportRequested, ActorID: p.UserID, Reason: reason, ExportID: e.ID, At: e.RequestedAt}
	err = s.changed(ctx, holdID, func(ctx context.Context, tx Store) error {
		if err := tx.InsertExport(ctx, e); err != nil {
			return err
		}
		if err := tx.InsertStep(ctx, st); err != nil {
			return err
		}
		return tx.Enqueue(ctx, e.ID)
	})
	if err != nil {
		return Export{}, err
	}
	s.p.Audit.Record(ctx, audit.Entry{Action: audit.HoldExportRequested, Target: holds.Target(holdID), Actor: p.UserID, KeyID: p.KeyID,
		Details: map[string]string{"step": st.ID.String(), "export": e.ID.String()}})
	return e, nil
}

// Exports lists a hold's exports, newest first.
func (s *Service) Exports(ctx context.Context, holdID uuid.UUID, limit int) ([]Export, error) {
	if _, err := holds.Caller(ctx); err != nil {
		return nil, err
	}
	if _, err := s.p.Store.Hold(ctx, holdID); err != nil {
		return nil, err
	}
	return s.p.Store.ExportsOf(ctx, holdID, limit)
}

// Export returns one export of a hold.
func (s *Service) Export(ctx context.Context, holdID, id uuid.UUID) (Export, error) {
	if _, err := holds.Caller(ctx); err != nil {
		return Export{}, err
	}
	e, err := s.p.Store.Export(ctx, id)
	if err == nil && e.HoldID != holdID {
		err = holds.ErrNotFound
	}
	return e, err
}

// dropParts removes an ended export's file and what its steps kept, and
// records that it has none unless a step that was still writing named more
// meanwhile (interrupted).
func (s *Service) dropParts(ctx context.Context, id uuid.UUID) error {
	e, err := s.p.Store.Export(ctx, id)
	if err != nil {
		return err
	}
	if err := deleteAll(ctx, s.p.Blobs, partKey(id), e.Parts); err != nil {
		return err
	}
	if err := s.deleteProgress(ctx, e); err != nil {
		return err
	}
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		cur, err := tx.ExportForUpdate(ctx, id)
		if err != nil || cur.Parts != e.Parts || cur.Steps != e.Steps {
			return err
		}
		cur.Parts, cur.Steps = 0, 0
		return tx.SaveExport(ctx, cur)
	})
}

// deleteAll removes the first n objects of key and any that follow, which a
// step that did not end may have stored without recording them. It removes
// the last first and stops at a failure, so what is left begins at the
// first and has no gap that would hide the rest from the next try.
func deleteAll(ctx context.Context, blobs blobparts.Blobs, key blobparts.Key, n int) error {
	for ; ; n++ {
		r, _, err := blobs.Get(ctx, key(n))
		if errors.Is(err, storage.ErrObjectNotFound) {
			break
		}
		if err != nil {
			return err
		}
		_ = r.Close()
	}
	for i := n - 1; i >= 0; i-- {
		if err := blobs.Delete(ctx, key(i)); err != nil && !errors.Is(err, storage.ErrObjectNotFound) {
			return err
		}
	}
	return nil
}

// changed runs write in a transaction that tells the compliance accounts.
func (s *Service) changed(ctx context.Context, holdID uuid.UUID, write func(context.Context, Store) error) error {
	to, err := s.p.Recipients.ComplianceIDs(ctx)
	if err != nil {
		return err
	}
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := write(ctx, tx); err != nil {
			return err
		}
		return tx.Changed(ctx, holdID, to)
	})
}

// auditEnd records in the audit log how an export ended.
func (s *Service) auditEnd(ctx context.Context, e Export) {
	outcome := audit.OutcomeSuccess
	if e.State == StateFailed {
		outcome = audit.OutcomeFailure
	}
	s.p.Audit.Record(ctx, audit.Entry{Action: audit.HoldExportFinished, Target: holds.Target(e.HoldID), Actor: e.RequestedBy, Outcome: outcome,
		Details: map[string]string{
			"export": e.ID.String(), "state": string(e.State), "sha256": e.SHA256, "keyId": e.KeyID,
			"messages": strconv.Itoa(e.Summary.Messages), "files": strconv.Itoa(e.Summary.Files), "conversations": strconv.Itoa(e.Summary.Conversations),
		}})
}

// Expire removes the file of every export ready for longer than Keep, or
// downloaded then and still there, and fails those that began no step
// in that time. It checks no caller; the retention sweep runs it.
func (s *Service) Expire(ctx context.Context, now time.Time) (int, error) {
	stale, err := s.p.Store.Stale(ctx, now.Add(-Keep))
	if err != nil {
		return 0, err
	}
	var errs []error
	for _, e := range stale {
		errs = append(errs, s.expire(ctx, e, now))
	}
	return len(stale), errors.Join(errs...)
}

// expire ends one stale export: it locks the export and skips it when it
// moved since Stale read it (a download at the edge of Keep wins, and so
// does a step that began), marks it ended, and only then deletes its parts,
// which no download can claim any more. Parts left by a failed deletion bring it back (Stale).
func (s *Service) expire(ctx context.Context, e Export, now time.Time) error {
	moved := false
	err := s.changed(ctx, e.HoldID, func(ctx context.Context, tx Store) error {
		cur, err := tx.ExportForUpdate(ctx, e.ID)
		if err != nil {
			return err
		}
		if moved = cur.State != e.State || cur.Parts != e.Parts || cur.Steps != e.Steps || !cur.progressed().Equal(e.progressed()); moved {
			return nil
		}
		switch cur.State {
		case StateQueued, StateRunning:
			cur.State, cur.Failure, cur.FinishedAt = StateFailed, "interrupted", now
			cur.Parts = max(cur.Parts, 1) // brings it back when the deletion fails
		case StateReady:
			cur.State = StateExpired
		}
		e = cur
		return tx.SaveExport(ctx, cur)
	})
	if err != nil || moved {
		return err
	}
	return s.dropParts(ctx, e.ID)
}

// ErasePerson drops the person from the exports they asked for or
// downloaded. It checks no caller.
func (s *Service) ErasePerson(ctx context.Context, person uuid.UUID) error {
	return s.p.Store.ForgetActor(ctx, person)
}
