// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package imports

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/mattermost"
)

// Service runs the imports. Every operation is an admin's; the steps of
// a run (Step) are a job's, under the rights of the admin who started it.
type Service struct {
	p        Ports
	settings Settings
}

// NewService returns the service on p within s.
func NewService(p Ports, s Settings) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Log == nil {
		p.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{p: p, settings: s}
}

// MaxArchiveSize is the largest archive this instance takes.
func (s *Service) MaxArchiveSize() int64 { return s.settings.MaxArchiveSize }

// Admin returns the caller if they act as an admin; every operation of
// the module is an admin's.
func Admin(ctx context.Context) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, err
	}
	if !p.ActsAsAdmin() {
		return identity.Principal{}, ErrForbidden
	}
	return p, nil
}

// Upload stores an admin's archive, at most Settings.MaxArchiveSize, and
// queues its reading (upload).
func (s *Service) Upload(ctx context.Context, body io.Reader, length int64) (Run, error) {
	p, err := Admin(ctx)
	if err != nil {
		return Run{}, err
	}
	return s.upload(ctx, body, length, s.settings.MaxArchiveSize, &p.UserID, audit.Entry{Actor: p.UserID, KeyID: p.KeyID})
}

// UploadFromHost stores an archive the operator handed over on the host
// (aiyori import-archive) and queues its reading as Upload does. It takes
// up to MaxArchiveSize whatever IMPORT_MAX_ARCHIVE_MB says, which bounds
// what crosses HTTP; size is the file's. The run is nobody's until an
// admin starts it, and the audit log names the operator.
func (s *Service) UploadFromHost(ctx context.Context, body io.Reader, size int64) (Run, error) {
	return s.upload(ctx, body, size, MaxArchiveSize, nil, audit.Entry{Details: map[string]string{"by": "operator"}})
}

// upload stores an archive of at most limit bytes and queues its
// reading; the import is analyzing until its teams and bots are known.
// One import holds an archive at a time (ErrConflict while another does):
// its run is recorded, uploading, before the archive is stored, so a
// crash leaves the archive to Delete and the sweep, and shows that it goes
// on while it does (storing). An upload that fails leaves neither. The
// audit log records import.created as e's actor.
func (s *Service) upload(ctx context.Context, body io.Reader, length, limit int64, by *uuid.UUID, e audit.Entry) (Run, error) {
	now := s.p.Now()
	r := Run{ID: uuid.NewV7(), State: StateUploading, CreatedAt: now, UpdatedAt: now, CreatedBy: by}
	if err := s.p.Store.InsertRun(ctx, r); err != nil {
		if errors.Is(err, ErrConflict) {
			return Run{}, fmt.Errorf("%w: another import holds an archive; finish or delete it first", ErrConflict)
		}
		return Run{}, err
	}
	size, err := s.storing(ctx, r.ID, func(ctx context.Context) (int64, error) {
		return mattermost.StoreArchive(ctx, s.p.Blobs, r.ID, body, length, limit)
	})
	if err == nil && size == 0 {
		err = fmt.Errorf("%w: the body is empty", ErrInvalidInput)
	}
	if err != nil {
		if err = s.abandon(ctx, r, err); errors.Is(err, ErrTooLarge) {
			return Run{}, fmt.Errorf("%w: at most %d MiB", ErrTooLarge, limit>>20)
		}
		return Run{}, err
	}
	uploading := r
	r.State, r.ArchiveSize, r.Archived, r.UpdatedAt = StateAnalyzing, size, true, s.p.Now()
	err = s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.SaveRun(ctx, r); err != nil {
			return err
		}
		return s.Queue(ctx, tx, r.ID)
	})
	if err != nil {
		return Run{}, s.abandon(ctx, uploading, err)
	}
	e.Action, e.Target = audit.ImportCreated, "imports/"+r.ID.String()
	d := map[string]string{"bytes": strconv.FormatInt(size, 10)}
	maps.Copy(d, e.Details)
	e.Details = d
	s.p.Audit.Record(ctx, e)
	return r, nil
}

// errDeleted is an upload whose run an admin deleted meanwhile.
var errDeleted = fmt.Errorf("%w: the import was deleted while its archive uploaded", ErrConflict)

// abandon removes what the failed upload of r stored, its archive and
// then its run, and returns why it failed. Without its run nothing would
// ever find the archive, so while the archive cannot be deleted its run
// stays for Delete (keepRun), and the log names the archive.
func (s *Service) abandon(ctx context.Context, r Run, why error) error {
	ctx = context.WithoutCancel(ctx)
	key := mattermost.ArchiveKey(r.ID)
	if err := s.p.Blobs.Delete(ctx, key); err != nil {
		err = fmt.Errorf("imports: the archive %s of a failed upload stays: %w", key, errors.Join(err, s.keepRun(ctx, r)))
		s.p.Log.LogAttrs(ctx, slog.LevelError, "delete the archive of a failed upload", slog.String("key", key), slog.Any("error", err))
		return errors.Join(why, err)
	}
	err := s.p.Store.DeleteRun(ctx, r.ID)
	if errors.Is(err, ErrNotFound) {
		return errDeleted // which is why it failed, or why it cannot go on
	}
	return errors.Join(why, err)
}

// keepRun leaves the uploading run r recorded, for Delete and the sweep;
// one deleted meanwhile comes back. While another import holds an archive
// it comes back as interrupted, which takes no archive's place: Delete
// still removes what it stored.
func (s *Service) keepRun(ctx context.Context, r Run) error {
	err := s.p.Store.InsertRun(ctx, r)
	if !errors.Is(err, ErrConflict) {
		return err
	}
	if _, err := s.p.Store.Run(ctx, r.ID); !errors.Is(err, ErrNotFound) {
		return err // none: it is still there
	}
	r.State, r.Failure = StateFailed, FailureInterrupted
	return s.p.Store.InsertRun(ctx, r)
}

// storing runs store while it says every so often that the run uploads,
// so a long upload is not taken for interrupted (stalled); it stops store
// once the run is gone.
func (s *Service) storing(ctx context.Context, runID uuid.UUID, store func(context.Context) (int64, error)) (int64, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	beats := time.NewTicker(s.settings.StalledAfter / 5)
	defer beats.Stop()
	ended := make(chan struct{})
	var beating sync.WaitGroup
	beating.Go(func() {
		for {
			select {
			case <-ended:
				return
			case <-beats.C:
				// Another error passes: a beat missed is made up by the next.
				if errors.Is(s.p.Store.Uploading(ctx, runID, s.p.Now()), ErrNotFound) {
					stop()
				}
			}
		}
	})
	size, err := store(ctx)
	close(ended)
	beating.Wait()
	return size, err
}

// Queue queues the run's next step and tells the admins, in tx.
func (s *Service) Queue(ctx context.Context, tx Store, runID uuid.UUID) error {
	if err := tx.Enqueue(ctx, runID); err != nil {
		return err
	}
	return s.Updated(ctx, tx, runID)
}

// Updated tells the admins that the run changed, in tx.
func (s *Service) Updated(ctx context.Context, tx Store, runID uuid.UUID) error {
	return tx.Updated(ctx, runID)
}

// maxPage is the most runs a page lists.
const maxPage = 50

// Runs lists the imports newest first, older than before (zero for the newest).
func (s *Service) Runs(ctx context.Context, before uuid.UUID, limit int) ([]Run, bool, error) {
	if _, err := Admin(ctx); err != nil {
		return nil, false, err
	}
	if before == (uuid.UUID{}) {
		before = uuid.Max()
	}
	limit = min(max(cmp.Or(limit, maxPage), 1), maxPage)
	runs, err := s.p.Store.Runs(ctx, before, limit+1)
	if err != nil {
		return nil, false, err
	}
	more := len(runs) > limit
	runs = runs[:min(len(runs), limit)]
	for i := range runs {
		runs[i] = s.view(runs[i])
	}
	return runs, more, nil
}

// Run returns one import with its first problems.
func (s *Service) Run(ctx context.Context, id uuid.UUID) (Run, error) {
	if _, err := Admin(ctx); err != nil {
		return Run{}, err
	}
	r, err := s.p.Store.Run(ctx, id)
	if err != nil {
		return Run{}, err
	}
	if r.Problems, err = s.p.Store.Problems(ctx, id, MaxProblemsShown); err != nil {
		return Run{}, err
	}
	return s.view(r), nil
}

// view shows a running import whose job went quiet as interrupted.
func (s *Service) view(r Run) Run {
	if r.State.busy() && s.stalled(r) {
		r.State, r.Failure = StateFailed, FailureInterrupted
	}
	return r
}

func (s *Service) stalled(r Run) bool { return s.p.Now().Sub(r.UpdatedAt) > s.settings.StalledAfter }

// Start imports a team of a read archive, with the bots the admin
// confirms, or goes on with an import that was interrupted or stopped for
// its people, whose team and bots stay. A ready run's suggestions are
// checked again first (confirmed).
func (s *Service) Start(ctx context.Context, id uuid.UUID, team string, bots []string) (Run, error) {
	p, err := Admin(ctx)
	if err != nil {
		return Run{}, err
	}
	if err := s.confirmed(ctx, id); err != nil {
		return Run{}, err
	}
	var started Run
	err = s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		r, err := tx.RunForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if err := s.startable(r, team, bots); err != nil {
			return err
		}
		if r.State == StateReady && r.Team == "" {
			r.Team, r.ConfirmedBots, r.LinesDone, r.Offset = team, slices.Compact(slices.Sorted(slices.Values(bots))), 0, 0
		}
		r.State, r.Failure, r.UpdatedAt = StateImporting, "", s.p.Now()
		if r.CreatedBy == nil || *r.CreatedBy != p.UserID {
			r.CreatedBy = &p.UserID // the job acts for the admin who started it
		}
		started = r
		if err := tx.SaveRun(ctx, r); err != nil {
			return err
		}
		return s.Queue(ctx, tx, r.ID)
	})
	return started, err
}

// confirmed checks a ready run's suggestions again (Mapping.Recheck): a
// person preselected for an account that is no longer an enabled
// member's is skipped, and the run does not start until an admin saw its
// people again.
func (s *Service) confirmed(ctx context.Context, id uuid.UUID) error {
	r, err := s.p.Store.Run(ctx, id)
	if err != nil || r.State != StateReady {
		return err
	}
	n, err := s.p.Mapping.Recheck(ctx, id)
	if err == nil && n > 0 {
		return fmt.Errorf("%w: the accounts of %d people changed since they were suggested; check the people, then start again", ErrConflict, n)
	}
	return err
}

func (s *Service) startable(r Run, team string, bots []string) error {
	switch {
	case !r.Archived:
		return fmt.Errorf("%w: the archive is gone", ErrConflict)
	case r.State == StateReady && r.Team != "":
		return nil // stopped for its people; it goes on as it was
	case r.State == StateReady:
		if !slices.ContainsFunc(r.Teams, func(t Team) bool { return t.Name == team }) {
			return fmt.Errorf("%w: team: not a team of the archive", ErrInvalidInput)
		}
		for _, b := range bots {
			if !slices.ContainsFunc(r.Bots, func(x Bot) bool { return x.Username == b }) {
				return fmt.Errorf("%w: bots: not a bot of the archive", ErrInvalidInput)
			}
		}
		return nil
	case r.Team != "" && (r.State == StateFailed && r.Failure == FailureInterrupted || r.State.Running() && s.stalled(r)):
		return nil
	}
	return fmt.Errorf("%w: the import is %s", ErrConflict, r.State)
}

// Delete removes an import's archive and record; what it imported and
// the keys of its objects stay, so a later import finds them.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	if _, err := Admin(ctx); err != nil {
		return err
	}
	r, err := s.p.Store.Run(ctx, id)
	if err != nil {
		return err
	}
	if r.State.busy() && !s.stalled(r) {
		return fmt.Errorf("%w: the import is %s", ErrConflict, r.State)
	}
	if err := mattermost.DeleteArchive(ctx, s.p.Blobs, r.ID, r.JSONLSize); err != nil {
		return err
	}
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.DeleteRun(ctx, id); err != nil {
			return err
		}
		return s.Updated(ctx, tx, id)
	})
}
