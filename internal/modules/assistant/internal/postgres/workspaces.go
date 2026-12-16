// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// Workspaces implements workfiles.Store and workfiles.CommandRuns on the
// schema assistant, for the api (ADR 0030).
type Workspaces struct {
	pool *pgxbackend.Pool
	held HeldScope
}

// HeldScope reads what legal holds keep by conversation and person
// (chat's records.Service.HeldScope).
type HeldScope func(ctx context.Context) (records.HeldScope, error)

// NewWorkspaces returns the workspaces on pool, whose removals keep what
// held names.
func NewWorkspaces(pool *pgxbackend.Pool, held HeldScope) *Workspaces {
	return &Workspaces{pool: pool, held: held}
}

// heldIn locks the holds in q's transaction (chat.HoldsLock, shared) and
// reads them by held, so a hold committed before a removal is seen and
// one after it waits; without held it refuses.
func heldIn(ctx context.Context, q *gen.Queries, held HeldScope) (records.HeldScope, error) {
	if held == nil {
		return records.HeldScope{}, errNoHolds
	}
	if err := q.LockHolds(ctx); err != nil {
		return records.HeldScope{}, err
	}
	return held(ctx)
}

var _ workfiles.Store = (*Workspaces)(nil)

// Open implements workfiles.Store.
func (w *Workspaces) Open(ctx context.Context, c workfiles.Conversation, at time.Time) (uuid.UUID, error) {
	return w.q(ctx).OpenWorkspace(ctx, gen.OpenWorkspaceParams{ID: uuid.NewV7(), ChannelID: c.ChannelID, ThreadRootID: nullable(c.ThreadRootID), At: at})
}

// Files implements workfiles.Store.
func (w *Workspaces) Files(ctx context.Context, workspace uuid.UUID) ([]workfiles.Stored, error) {
	return filesOf(ctx, w.q(ctx), workspace)
}

func filesOf(ctx context.Context, q *gen.Queries, workspace uuid.UUID) ([]workfiles.Stored, error) {
	rows, err := q.WorkspaceFiles(ctx, workspace)
	if err != nil {
		return nil, err
	}
	out := make([]workfiles.Stored, len(rows))
	for i, r := range rows {
		out[i] = stored(gen.WorkspaceFileRow(r))
	}
	return out, nil
}

func stored(r gen.WorkspaceFileRow) workfiles.Stored {
	return workfiles.Stored{Path: r.Path, Size: r.Size, UpdatedAt: r.UpdatedAt, Blob: r.Blob, WrittenBy: r.WrittenBy}
}

// File implements workfiles.Store.
func (w *Workspaces) File(ctx context.Context, workspace uuid.UUID, path string) (workfiles.Stored, error) {
	row, err := w.q(ctx).WorkspaceFile(ctx, gen.WorkspaceFileParams{WorkspaceID: workspace, Path: path})
	if errors.Is(err, pgx.ErrNoRows) {
		return workfiles.Stored{}, workfiles.ErrNoFile
	}
	return stored(row), err
}

// Change implements workfiles.Store: the workspace's row is locked while
// decide reads its files, so writes to one workspace go one at a time.
func (w *Workspaces) Change(ctx context.Context, workspace uuid.UUID, decide func([]workfiles.Stored) (workfiles.Change, error)) (workfiles.Change, error) {
	var done workfiles.Change
	err := w.pool.InTx(ctx, func(ctx context.Context) error {
		q := w.q(ctx)
		channel, err := q.LockWorkspace(ctx, workspace)
		if err != nil {
			return err
		}
		h, err := heldIn(ctx, q, w.held)
		if err != nil {
			return err
		}
		current, err := filesOf(ctx, q, workspace)
		if err != nil {
			return err
		}
		ch, err := decide(current)
		if err != nil {
			return err
		}
		done, err = change(ctx, q, kept{workspace: workspace, channel: channel, held: h, at: time.Now()}, current, ch)
		return err
	})
	return done, err
}

// kept is where a change happens and what legal holds keep there.
type kept struct {
	workspace, channel uuid.UUID
	held               records.HeldScope
	at                 time.Time
}

// replace lets go of old, which a change replaced: a version a legal hold
// keeps (the channel, or a custodian it was written for) moves to the
// held versions and keeps its bytes; any other is named for deletion.
func (k kept) replace(ctx context.Context, q *gen.Queries, old workfiles.Stored, ch *workfiles.Change) error {
	if !slices.Contains(k.held.Channels, k.channel) && !slices.Contains(k.held.Custodians, old.WrittenBy) {
		ch.Replaced = append(ch.Replaced, old.Blob)
		return nil
	}
	return q.KeepWorkspaceFile(ctx, gen.KeepWorkspaceFileParams{
		ID: uuid.NewV7(), WorkspaceID: k.workspace, Path: old.Path, Blob: old.Blob, Size: old.Size,
		WrittenBy: old.WrittenBy, UpdatedAt: old.UpdatedAt, ReplacedAt: k.at,
	})
}

// change writes ch over current and names the blobs it replaced.
func change(ctx context.Context, q *gen.Queries, k kept, current []workfiles.Stored, ch workfiles.Change) (workfiles.Change, error) {
	workspace := k.workspace
	files := map[string]workfiles.Stored{}
	for _, f := range current {
		files[f.Path] = f
	}
	for _, p := range ch.Remove {
		if err := q.DeleteWorkspaceFile(ctx, gen.DeleteWorkspaceFileParams{WorkspaceID: workspace, Path: p}); err != nil {
			return workfiles.Change{}, err
		}
		if old, ok := files[p]; ok {
			if err := k.replace(ctx, q, old, &ch); err != nil {
				return workfiles.Change{}, err
			}
		}
	}
	for _, f := range ch.Put {
		if err := q.PutWorkspaceFile(ctx, gen.PutWorkspaceFileParams{
			WorkspaceID: workspace, Path: f.Path, Blob: f.Blob, Size: f.Size, WrittenBy: f.WrittenBy, UpdatedAt: f.UpdatedAt,
		}); err != nil {
			return workfiles.Change{}, err
		}
		if old, ok := files[f.Path]; ok {
			if err := k.replace(ctx, q, old, &ch); err != nil {
				return workfiles.Change{}, err
			}
		}
	}
	return ch, nil
}

// Expired implements workfiles.Store.
func (w *Workspaces) Expired(ctx context.Context, before time.Time) ([]uuid.UUID, error) {
	// A filter only, so held workspaces fill no batch; Expire decides.
	if w.held == nil {
		return nil, errNoHolds
	}
	h, err := w.held(ctx)
	if err != nil {
		return nil, err
	}
	return w.q(ctx).ExpiredWorkspaces(ctx, gen.ExpiredWorkspacesParams{Before: before, HeldChannels: h.Channels, Custodians: h.Custodians})
}

// Expire implements workfiles.Store: under the workspace's lock, so no
// write or use passes between reading its files and deleting them.
func (w *Workspaces) Expire(ctx context.Context, workspace uuid.UUID, before time.Time) ([]string, bool, error) {
	var blobs []string
	deleted := false
	err := w.pool.InTx(ctx, func(ctx context.Context) error {
		q := w.q(ctx)
		if _, err := q.LockWorkspace(ctx, workspace); err != nil {
			return err
		}
		h, err := heldIn(ctx, q, w.held)
		if err != nil {
			return err
		}
		files, err := filesOf(ctx, q, workspace)
		if err != nil {
			return err
		}
		n, err := q.DeleteExpiredWorkspace(ctx, gen.DeleteExpiredWorkspaceParams{ID: workspace, Before: before, HeldChannels: h.Channels, Custodians: h.Custodians})
		if err != nil || n == 0 {
			return err
		}
		deleted = true
		for _, f := range files {
			blobs = append(blobs, f.Blob)
		}
		return nil
	})
	return blobs, deleted, err
}

// WrittenBy implements workfiles.Personal.
func (w *Workspaces) WrittenBy(ctx context.Context, person uuid.UUID) ([]workfiles.Written, error) {
	rows, err := w.q(ctx).FilesWrittenBy(ctx, person)
	if err != nil {
		return nil, err
	}
	out := make([]workfiles.Written, len(rows))
	for i, r := range rows {
		out[i] = workfiles.Written{
			Path: r.Path, Size: r.Size, UpdatedAt: r.UpdatedAt, Blob: r.Blob, WrittenBy: person, ChannelID: r.ChannelID, ThreadRootID: maybe.Value(r.ThreadRootID),
		}
	}
	return out, nil
}

// EraseWrittenBy implements workfiles.Personal.
func (w *Workspaces) EraseWrittenBy(ctx context.Context, person uuid.UUID) ([]string, error) {
	return w.inHolds(ctx, func(q *gen.Queries, h records.HeldScope) ([]string, error) {
		return q.DeleteFilesWrittenBy(ctx, gen.DeleteFilesWrittenByParams{WrittenBy: person, HeldChannels: h.Channels, Custodians: h.Custodians})
	})
}

// ExpireFiles implements workfiles.Personal.
func (w *Workspaces) ExpireFiles(ctx context.Context, e records.Expiry) ([]string, error) {
	return w.inHolds(ctx, func(q *gen.Queries, h records.HeldScope) ([]string, error) {
		return q.ExpireWorkspaceFiles(ctx, gen.ExpireWorkspaceFilesParams{Before: e.Before, ChannelID: e.Channel, HeldChannels: h.Channels, Custodians: h.Custodians})
	})
}

// inHolds runs remove in a transaction with the holds read in it (heldIn).
func (w *Workspaces) inHolds(ctx context.Context, remove func(*gen.Queries, records.HeldScope) ([]string, error)) ([]string, error) {
	var blobs []string
	err := w.pool.InTx(ctx, func(ctx context.Context) error {
		q := w.q(ctx)
		h, err := heldIn(ctx, q, w.held)
		if err != nil {
			return err
		}
		blobs, err = remove(q, h)
		return err
	})
	return blobs, err
}

// CommandRunOf implements workfiles.CommandRuns.
func (w *Workspaces) CommandRunOf(ctx context.Context, sandboxRunID uuid.UUID) (workfiles.CommandRun, error) {
	row, err := w.q(ctx).CommandRunOf(ctx, sandboxRunID)
	if errors.Is(err, pgx.ErrNoRows) {
		return workfiles.CommandRun{}, assistant.ErrNotFound
	}
	return workfiles.CommandRun(row), err
}

// Named implements workfiles.Store.
func (w *Workspaces) Named(ctx context.Context, blobs []string) ([]string, error) {
	return w.q(ctx).NamedWorkspaceBlobs(ctx, blobs)
}

// ReleaseKept implements workfiles.Store: it deletes the old versions no
// legal hold keeps any more, under chat.HoldsLock, and counts them; the
// purge takes their bytes, which no file names then.
func (w *Workspaces) ReleaseKept(ctx context.Context) (int, error) {
	n := int64(0)
	err := w.pool.InTx(ctx, func(ctx context.Context) error {
		q := w.q(ctx)
		h, err := heldIn(ctx, q, w.held)
		if err != nil {
			return err
		}
		n, err = q.ReleaseHeldWorkspaceFiles(ctx, gen.ReleaseHeldWorkspaceFilesParams{HeldChannels: h.Channels, Custodians: h.Custodians})
		return err
	})
	return int(n), err
}
