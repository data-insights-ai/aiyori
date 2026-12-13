// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// Workspaces is an in-memory workfiles.Store: the workspaces by their
// conversation, each with its files, one change at a time.
type Workspaces struct {
	mu    sync.Mutex
	ids   map[workfiles.Conversation]uuid.UUID
	of    map[uuid.UUID]workfiles.Conversation
	used  map[uuid.UUID]time.Time
	files map[uuid.UUID]map[string]workfiles.Stored
	held  records.HeldScope
	// old are the replaced versions a legal hold keeps, by workspace.
	old map[uuid.UUID][]workfiles.Stored
}

// Hold makes the store keep what held names, as legal holds do.
func (w *Workspaces) Hold(held records.HeldScope) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.held = held
}

// keeps reports whether a hold keeps a file of workspace id.
func (w *Workspaces) keeps(id uuid.UUID, f workfiles.Stored) bool {
	return slices.Contains(w.held.Channels, w.of[id].ChannelID) || slices.Contains(w.held.Custodians, f.WrittenBy)
}

// kept reports whether a hold keeps any file of workspace id, or its channel.
func (w *Workspaces) kept(id uuid.UUID) bool {
	if slices.Contains(w.held.Channels, w.of[id].ChannelID) || len(w.old[id]) > 0 {
		return true
	}
	for _, f := range w.files[id] {
		if w.keeps(id, f) {
			return true
		}
	}
	return false
}

var _ workfiles.Store = (*Workspaces)(nil)

// NewWorkspaces returns an empty store.
func NewWorkspaces() *Workspaces {
	return &Workspaces{ids: map[workfiles.Conversation]uuid.UUID{}, of: map[uuid.UUID]workfiles.Conversation{}, used: map[uuid.UUID]time.Time{},
		files: map[uuid.UUID]map[string]workfiles.Stored{}, old: map[uuid.UUID][]workfiles.Stored{}}
}

// Open implements workfiles.Store.
func (w *Workspaces) Open(_ context.Context, c workfiles.Conversation, at time.Time) (uuid.UUID, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	id, ok := w.ids[c]
	if !ok {
		id = uuid.NewV7()
		w.ids[c], w.of[id], w.files[id] = id, c, map[string]workfiles.Stored{}
	}
	w.used[id] = at
	return id, nil
}

// Of is the workspace of a conversation; false when there is none.
func (w *Workspaces) Of(c workfiles.Conversation) (uuid.UUID, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	id, ok := w.ids[c]
	return id, ok
}

// Files implements workfiles.Store.
func (w *Workspaces) Files(_ context.Context, id uuid.UUID) ([]workfiles.Stored, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.sorted(id), nil
}

func (w *Workspaces) sorted(id uuid.UUID) []workfiles.Stored {
	out := slices.Collect(maps.Values(w.files[id]))
	slices.SortFunc(out, func(a, b workfiles.Stored) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// File implements workfiles.Store.
func (w *Workspaces) File(_ context.Context, id uuid.UUID, path string) (workfiles.Stored, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f, ok := w.files[id][path]
	if !ok {
		return workfiles.Stored{}, workfiles.ErrNoFile
	}
	return f, nil
}

// Change implements workfiles.Store.
func (w *Workspaces) Change(_ context.Context, id uuid.UUID, decide func([]workfiles.Stored) (workfiles.Change, error)) (workfiles.Change, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	ch, err := decide(w.sorted(id))
	if err != nil {
		return workfiles.Change{}, err
	}
	for _, p := range ch.Remove {
		if old, ok := w.files[id][p]; ok {
			w.replace(id, old, &ch)
		}
		delete(w.files[id], p)
	}
	for _, f := range ch.Put {
		if old, ok := w.files[id][f.Path]; ok {
			w.replace(id, old, &ch)
		}
		w.files[id][f.Path] = f
	}
	return ch, nil
}

// replace keeps old when a legal hold covers it, as the postgres store
// does, and names its blob for deletion otherwise.
func (w *Workspaces) replace(id uuid.UUID, old workfiles.Stored, ch *workfiles.Change) {
	if w.keeps(id, old) {
		w.old[id] = append(w.old[id], old)
		return
	}
	ch.Replaced = append(ch.Replaced, old.Blob)
}

// ReleaseKept implements workfiles.Store.
func (w *Workspaces) ReleaseKept(context.Context) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := 0
	for id, old := range w.old {
		w.old[id] = slices.DeleteFunc(old, func(f workfiles.Stored) bool {
			if w.keeps(id, f) {
				return false
			}
			n++
			return true
		})
	}
	return n, nil
}

// Expired implements workfiles.Store.
func (w *Workspaces) Expired(_ context.Context, before time.Time) ([]uuid.UUID, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []uuid.UUID
	for id, at := range w.used {
		if at.Before(before) && !w.kept(id) {
			out = append(out, id)
		}
	}
	// The longest unused first, as the store lists them.
	slices.SortFunc(out, func(a, b uuid.UUID) int { return cmp.Or(w.used[a].Compare(w.used[b]), a.Compare(b)) })
	return out, nil
}

// Expire implements workfiles.Store.
func (w *Workspaces) Expire(_ context.Context, id uuid.UUID, before time.Time) ([]string, bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	used, ok := w.used[id]
	if !ok || !used.Before(before) || w.kept(id) {
		return nil, false, nil
	}
	var blobs []string
	for _, f := range w.files[id] {
		blobs = append(blobs, f.Blob)
	}
	delete(w.ids, w.of[id])
	delete(w.of, id)
	delete(w.used, id)
	delete(w.files, id)
	return blobs, true, nil
}

// Named implements workfiles.Store.
func (w *Workspaces) Named(_ context.Context, blobs []string) ([]string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for id, files := range w.files {
		for _, f := range slices.Concat(slices.Collect(maps.Values(files)), w.old[id]) {
			if slices.Contains(blobs, f.Blob) {
				out = append(out, f.Blob)
			}
		}
	}
	return out, nil
}

// WrittenBy implements workfiles.Personal.
func (w *Workspaces) WrittenBy(_ context.Context, person uuid.UUID) ([]workfiles.Written, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []workfiles.Written
	for id, files := range w.files {
		for _, f := range slices.Concat(slices.Collect(maps.Values(files)), w.old[id]) {
			if f.WrittenBy == person {
				out = append(out, workfiles.Written{Stored: f, Conversation: w.of[id]})
			}
		}
	}
	// Oldest first, as the store lists them.
	slices.SortFunc(out, func(a, b workfiles.Written) int {
		return cmp.Or(a.UpdatedAt.Compare(b.UpdatedAt), strings.Compare(a.Path, b.Path))
	})
	return out, nil
}

// EraseWrittenBy implements workfiles.Personal.
func (w *Workspaces) EraseWrittenBy(_ context.Context, person uuid.UUID) ([]string, error) {
	return w.drop(func(id uuid.UUID, f workfiles.Stored) bool { return f.WrittenBy == person && !w.keeps(id, f) }), nil
}

// ExpireFiles implements workfiles.Personal.
func (w *Workspaces) ExpireFiles(_ context.Context, e records.Expiry) ([]string, error) {
	return w.drop(func(id uuid.UUID, f workfiles.Stored) bool {
		return f.UpdatedAt.Before(e.Before) && (e.Channel == uuid.UUID{} || w.of[id].ChannelID == e.Channel) && !w.keeps(id, f)
	}), nil
}

func (w *Workspaces) drop(match func(uuid.UUID, workfiles.Stored) bool) []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var blobs []string
	for id, files := range w.files {
		for p, f := range files {
			if match(id, f) {
				blobs = append(blobs, f.Blob)
				delete(files, p)
			}
		}
	}
	return blobs
}
