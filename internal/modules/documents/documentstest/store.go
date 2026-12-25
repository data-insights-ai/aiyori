// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package documentstest holds the documents module's in-memory store, the
// contract every store keeps, and a harness on the real chat service.
package documentstest

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

type kept struct {
	documents.Document
	state   documents.State
	commits []documents.Commit
	// saved is the version MarkSaved noted last.
	saved int
	// until is when another became the channel's document.
	until    time.Time
	versions []keptVersion
	comments []documents.Comment
	edits    []documents.Edit
	index    indexed
	// sealed is nil for one the server reads.
	sealed *sealed
}

// Store is a documents.Store in memory.
type Store struct {
	mu     sync.Mutex
	docs   map[uuid.UUID]kept
	policy documents.Policy
	events []documents.Event
	// BeforeDocument, when set, runs before each read of a document outside
	// a transaction, which fails with its error.
	BeforeDocument func() error
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{docs: map[uuid.UUID]kept{}, policy: documents.DefaultPolicy()}
}

var (
	_ documents.Store = (*Store)(nil)
	_ documents.Store = tx{}
)

// tx is the store inside InTx, which holds its lock. The context carries
// it, as the postgres store's: chat asks the module back inside a delete.
type tx struct{ s *Store }

type txKey struct{}

// lock is the store's lock, or nothing inside its transaction; the caller
// calls what it returns.
func (s *Store) lock(ctx context.Context) func() {
	if ctx.Value(txKey{}) == s {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

var errNoTx = errors.New("documentstest: outside InTx")

// InTx implements documents.Store: a failed fn leaves nothing behind.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, documents.Store) error) error {
	defer s.lock(ctx)()
	docs, policy, events := maps.Clone(s.docs), s.policy, len(s.events)
	if err := fn(context.WithValue(ctx, txKey{}, s), tx{s}); err != nil {
		s.docs, s.policy, s.events = docs, policy, s.events[:events]
		return err
	}
	return nil
}

// Events are the events written so far.
func (s *Store) Events() []documents.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.events)
}

// Forget drops a document's commits up to a version, as retention does.
func (s *Store) Forget(id uuid.UUID, upTo int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.docs[id]
	d.commits = slices.DeleteFunc(slices.Clone(d.commits), func(c documents.Commit) bool { return c.Version <= upTo })
	s.docs[id] = d
}

func locked[T any](ctx context.Context, s *Store, fn func(tx) (T, error)) (T, error) {
	defer s.lock(ctx)()
	return fn(tx{s})
}

// Emit implements documents.Store.
func (s *Store) Emit(context.Context, documents.Event) error { return errNoTx }

// Insert implements documents.Store.
func (s *Store) Insert(context.Context, documents.Document, documents.State, int) error {
	return errNoTx
}

// Lock implements documents.Store.
func (s *Store) Lock(context.Context, uuid.UUID) error { return errNoTx }

// Delete implements documents.Store.
func (s *Store) Delete(context.Context, uuid.UUID) error { return errNoTx }

// Append implements documents.Store.
func (s *Store) Append(context.Context, documents.Commit, documents.State) (bool, error) {
	return false, errNoTx
}

// Document implements documents.Store.
func (s *Store) Document(ctx context.Context, id uuid.UUID) (documents.Document, error) {
	if s.BeforeDocument != nil {
		if err := s.BeforeDocument(); err != nil {
			return documents.Document{}, err
		}
	}
	return locked(ctx, s, func(t tx) (documents.Document, error) { return t.Document(ctx, id) })
}

// State implements documents.Store.
func (s *Store) State(ctx context.Context, id uuid.UUID) (documents.Document, documents.State, error) {
	defer s.lock(ctx)()
	return tx{s}.State(ctx, id)
}

// ByMessage implements documents.Store.
func (s *Store) ByMessage(ctx context.Context, messageID uuid.UUID) (bool, error) {
	return locked(ctx, s, func(t tx) (bool, error) { return t.ByMessage(ctx, messageID) })
}

// Of implements documents.Store.
func (s *Store) Of(ctx context.Context, channelID, before uuid.UUID, limit int) ([]documents.Document, error) {
	return locked(ctx, s, func(t tx) ([]documents.Document, error) { return t.Of(ctx, channelID, before, limit) })
}

// Rename implements documents.Store.
func (s *Store) Rename(ctx context.Context, id uuid.UUID, title string, by uuid.UUID, at time.Time) (documents.Document, error) {
	return locked(ctx, s, func(t tx) (documents.Document, error) { return t.Rename(ctx, id, title, by, at) })
}

// ChannelDocument implements documents.Store.
func (s *Store) ChannelDocument(ctx context.Context, channelID uuid.UUID) (documents.Document, error) {
	return locked(ctx, s, func(t tx) (documents.Document, error) { return t.ChannelDocument(ctx, channelID) })
}

// SetChannelDocument implements documents.Store.
func (s *Store) SetChannelDocument(context.Context, uuid.UUID, uuid.UUID, time.Time) (documents.Document, error) {
	return documents.Document{}, errNoTx
}

// SetMessage implements documents.Store.
func (s *Store) SetMessage(context.Context, uuid.UUID, uuid.UUID) (documents.Document, error) {
	return documents.Document{}, errNoTx
}

// CommitByRef implements documents.Store.
func (s *Store) CommitByRef(ctx context.Context, id, ref uuid.UUID) (documents.Commit, error) {
	return locked(ctx, s, func(t tx) (documents.Commit, error) { return t.CommitByRef(ctx, id, ref) })
}

// Commits implements documents.Store.
func (s *Store) Commits(ctx context.Context, id uuid.UUID, after, limit, bytes int) ([]documents.Commit, error) {
	return locked(ctx, s, func(t tx) ([]documents.Commit, error) { return t.Commits(ctx, id, after, limit, bytes) })
}

// Policy implements documents.Store.
func (s *Store) Policy(ctx context.Context) (documents.Policy, error) {
	return locked(ctx, s, func(t tx) (documents.Policy, error) { return t.Policy(ctx) })
}

// SetPolicy implements documents.Store.
func (s *Store) SetPolicy(ctx context.Context, p documents.Policy, from int) error {
	defer s.lock(ctx)()
	return tx{s}.SetPolicy(ctx, p, from)
}

// CreatedBy implements documents.Store.
func (s *Store) CreatedBy(ctx context.Context, person uuid.UUID) ([]documents.Document, error) {
	return locked(ctx, s, func(t tx) ([]documents.Document, error) { return t.CreatedBy(ctx, person) })
}

// CommitsBy implements documents.Store.
func (s *Store) CommitsBy(ctx context.Context, person uuid.UUID, after documents.Commit, limit int) ([]documents.Commit, error) {
	return locked(ctx, s, func(t tx) ([]documents.Commit, error) { return t.CommitsBy(ctx, person, after, limit) })
}

func (t tx) InTx(ctx context.Context, fn func(context.Context, documents.Store) error) error {
	return fn(ctx, t)
}

func (t tx) Emit(_ context.Context, e documents.Event) error {
	t.s.events = append(t.s.events, e)
	return nil
}

func (t tx) Insert(_ context.Context, d documents.Document, state documents.State, limit int) error {
	n := 0
	for _, o := range t.s.docs {
		if o.ChannelID == d.ChannelID {
			n++
		}
	}
	if n >= limit {
		return fmt.Errorf("%w: the conversation has %d documents, the most it may have", documents.ErrConflict, limit)
	}
	t.s.docs[d.ID] = kept{Document: d, state: state}
	return nil
}

func (t tx) Document(_ context.Context, id uuid.UUID) (documents.Document, error) {
	d, ok := t.s.docs[id]
	if !ok {
		return documents.Document{}, documents.ErrNotFound
	}
	return d.Document, nil
}

func (t tx) State(_ context.Context, id uuid.UUID) (documents.Document, documents.State, error) {
	d, ok := t.s.docs[id]
	if !ok {
		return documents.Document{}, documents.State{}, documents.ErrNotFound
	}
	return d.Document, d.state, nil
}

func (t tx) ByMessage(_ context.Context, messageID uuid.UUID) (bool, error) {
	for _, d := range t.s.docs {
		if d.MessageID == messageID {
			return true, nil
		}
	}
	return false, nil
}

func (t tx) Of(_ context.Context, channelID, before uuid.UUID, limit int) ([]documents.Document, error) {
	out := t.where(func(d documents.Document) bool {
		return d.ChannelID == channelID && (before == (uuid.UUID{}) || d.ID.Compare(before) < 0)
	})
	slices.Reverse(out)
	return out[:min(limit, len(out))], nil
}

// where are the documents keep takes, the oldest first.
func (t tx) where(keep func(documents.Document) bool) []documents.Document {
	out := []documents.Document{}
	for _, d := range t.s.docs {
		if keep(d.Document) {
			out = append(out, d.Document)
		}
	}
	slices.SortFunc(out, func(a, b documents.Document) int { return a.ID.Compare(b.ID) })
	return out
}

func (t tx) Rename(_ context.Context, id uuid.UUID, title string, by uuid.UUID, at time.Time) (documents.Document, error) {
	d, ok := t.s.docs[id]
	if !ok {
		return documents.Document{}, documents.ErrNotFound
	}
	d.Title, d.UpdatedBy, d.UpdatedAt = title, by, at
	t.s.docs[id] = d
	return d.Document, nil
}

func (t tx) ChannelDocument(_ context.Context, channelID uuid.UUID) (documents.Document, error) {
	of := t.where(func(d documents.Document) bool { return d.ChannelID == channelID && d.ChannelDocument })
	if len(of) == 0 {
		return documents.Document{}, documents.ErrNotFound
	}
	return of[0], nil
}

func (t tx) SetChannelDocument(ctx context.Context, channelID, id uuid.UUID, at time.Time) (documents.Document, error) {
	d, ok := t.s.docs[id]
	if !ok || d.ChannelID != channelID {
		return documents.Document{}, documents.ErrNotFound
	}
	if before, err := t.ChannelDocument(ctx, channelID); err == nil && before.ID != id {
		old := t.s.docs[before.ID]
		old.ChannelDocument, old.until = false, at
		t.s.docs[before.ID] = old
	}
	d.ChannelDocument, d.until = true, time.Time{}
	t.s.docs[id] = d
	return d.Document, nil
}

func (t tx) SetMessage(_ context.Context, id, messageID uuid.UUID) (documents.Document, error) {
	d, ok := t.s.docs[id]
	if !ok {
		return documents.Document{}, documents.ErrNotFound
	}
	d.MessageID = messageID
	t.s.docs[id] = d
	return d.Document, nil
}

func (t tx) Lock(ctx context.Context, id uuid.UUID) error {
	_, err := t.Document(ctx, id)
	return err
}

func (t tx) Delete(_ context.Context, id uuid.UUID) error {
	if _, ok := t.s.docs[id]; !ok {
		return documents.ErrNotFound
	}
	delete(t.s.docs, id)
	return nil
}

func (t tx) Append(_ context.Context, c documents.Commit, state documents.State) (bool, error) {
	d, ok := t.s.docs[c.DocumentID]
	sent := slices.ContainsFunc(d.commits, func(k documents.Commit) bool { return k.Ref == c.Ref })
	if !ok || d.Version != c.Version-1 || sent {
		return false, nil
	}
	d.Version, d.UpdatedBy, d.UpdatedAt, d.state = c.Version, c.By, c.At, state
	d.commits = append(slices.Clone(d.commits), c)
	t.s.docs[c.DocumentID] = d
	return true, nil
}

func (t tx) CommitByRef(_ context.Context, id, ref uuid.UUID) (documents.Commit, error) {
	for _, c := range t.s.docs[id].commits {
		if c.Ref == ref {
			return c, nil
		}
	}
	return documents.Commit{}, documents.ErrNotFound
}

func (t tx) Commits(_ context.Context, id uuid.UUID, after, limit, bytes int) ([]documents.Commit, error) {
	all := t.s.docs[id].commits
	i := slices.IndexFunc(all, func(c documents.Commit) bool { return c.Version == after+1 })
	if i < 0 {
		return nil, nil
	}
	var out []documents.Commit
	for size := 0; i < len(all) && len(out) < limit && size < bytes; i++ {
		size += len(all[i].Steps)
		out = append(out, all[i])
	}
	return out, nil
}

func (t tx) Policy(context.Context) (documents.Policy, error) { return t.s.policy, nil }

func (t tx) SetPolicy(_ context.Context, p documents.Policy, from int) error {
	if t.s.policy.Version != from {
		return documents.ErrStale
	}
	t.s.policy = p
	return nil
}

func (t tx) CreatedBy(_ context.Context, person uuid.UUID) ([]documents.Document, error) {
	return t.where(func(d documents.Document) bool { return d.CreatedBy == person }), nil
}

func (t tx) CommitsBy(_ context.Context, person uuid.UUID, after documents.Commit, limit int) ([]documents.Commit, error) {
	order := func(a, b documents.Commit) int {
		return cmp.Or(a.DocumentID.Compare(b.DocumentID), cmp.Compare(a.Version, b.Version))
	}
	out := []documents.Commit{}
	for _, d := range t.s.docs {
		for _, c := range d.commits {
			if c.By == person && order(c, after) > 0 {
				out = append(out, c)
			}
		}
	}
	slices.SortFunc(out, order)
	return out[:min(limit, len(out))], nil
}
