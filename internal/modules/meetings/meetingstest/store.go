// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package meetingstest has the meetings module's fakes: a store in memory
// and a meeting tool with its token endpoint in memory.
package meetingstest

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

type data struct {
	apps        map[meetings.Tool]meetings.App
	feeds       map[uuid.UUID]meetings.Feed
	imports     map[uuid.UUID]meetings.Import
	events      []meetings.Change
	calls       map[uuid.UUID]meetings.FollowedCall
	callImports map[uuid.UUID]meetings.CallImport
	settings    map[meetings.Tool]meetings.CallSettings
}

func (d data) clone() data {
	return data{
		maps.Clone(d.apps), maps.Clone(d.feeds), maps.Clone(d.imports), slices.Clone(d.events),
		maps.Clone(d.calls), maps.Clone(d.callImports), maps.Clone(d.settings),
	}
}

// Store is an in-memory meetings.Store. InTx works on a copy and keeps it
// only when fn succeeds, like a transaction.
type Store struct {
	m *moduletest.Memory[data]
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{m: moduletest.NewMemory(data{
		apps: map[meetings.Tool]meetings.App{}, feeds: map[uuid.UUID]meetings.Feed{}, imports: map[uuid.UUID]meetings.Import{},
		calls: map[uuid.UUID]meetings.FollowedCall{}, callImports: map[uuid.UUID]meetings.CallImport{},
		settings: map[meetings.Tool]meetings.CallSettings{},
	}, data.clone)}
}

var _ meetings.Store = (*Store)(nil)

func (s *Store) lock() func() { return s.m.Lock() }

func (s *Store) data() *data { return s.m.Data() }

// InTx implements meetings.Store.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, meetings.Store) error) error {
	return s.m.Tx(func(m *moduletest.Memory[data]) error { return fn(ctx, &Store{m: m}) })
}

// Emit implements meetings.Store: in a transaction only.
func (s *Store) Emit(_ context.Context, c meetings.Change) error {
	if !s.m.InTx() {
		return moduletest.ErrOutsideTx
	}
	s.data().events = append(s.data().events, c)
	return nil
}

// Events returns the events committed so far.
func (s *Store) Events() []meetings.Change {
	defer s.lock()()
	return slices.Clone(s.data().events)
}

// AllImports returns every import, oldest first.
func (s *Store) AllImports() []meetings.Import {
	defer s.lock()()
	return slices.SortedFunc(maps.Values(s.data().imports), func(a, b meetings.Import) int { return a.ID.Compare(b.ID) })
}

// StoredFeed returns a feed as stored, with its sealed tokens.
func (s *Store) StoredFeed(id uuid.UUID) meetings.Feed {
	defer s.lock()()
	return s.data().feeds[id]
}

// PutApp implements meetings.Store.
func (s *Store) PutApp(_ context.Context, a meetings.App) error {
	defer s.lock()()
	s.data().apps[a.Tool] = a
	return nil
}

// App implements meetings.Store.
func (s *Store) App(_ context.Context, tool meetings.Tool) (meetings.App, error) {
	defer s.lock()()
	a, ok := s.data().apps[tool]
	if !ok {
		return a, meetings.ErrNotFound
	}
	return a, nil
}

// Apps implements meetings.Store.
func (s *Store) Apps(context.Context) ([]meetings.App, error) {
	defer s.lock()()
	return slices.SortedFunc(maps.Values(s.data().apps), func(a, b meetings.App) int { return cmp.Compare(a.Tool, b.Tool) }), nil
}

// DeleteApp implements meetings.Store.
func (s *Store) DeleteApp(_ context.Context, tool meetings.Tool) error {
	defer s.lock()()
	if _, ok := s.data().apps[tool]; !ok {
		return meetings.ErrNotFound
	}
	for _, f := range s.data().feeds {
		if f.Tool == tool {
			return meetings.ErrConflict
		}
	}
	// The calls have no foreign key to the app; the service ends them first.
	delete(s.data().apps, tool)
	return nil
}

// errNoRow is the fake's answer to a row whose foreign key names none,
// which the database refuses.
var errNoRow = errors.New("meetingstest: the row it belongs to does not exist")

// InsertFeed implements meetings.Store: of a tool set up, with no
// assistant's key and no refusal yet, as the insert writes neither.
func (s *Store) InsertFeed(_ context.Context, f meetings.Feed) error {
	defer s.lock()()
	if _, ok := s.data().apps[f.Tool]; !ok {
		return errNoRow
	}
	f.AssistantKeyID, f.RefusedAt = uuid.UUID{}, nil
	s.data().feeds[f.ID] = f
	return nil
}

// Feed implements meetings.Store.
func (s *Store) Feed(_ context.Context, id uuid.UUID) (meetings.Feed, error) {
	defer s.lock()()
	f, ok := s.data().feeds[id]
	if !ok {
		return f, meetings.ErrNotFound
	}
	return f, nil
}

func (s *Store) feeds(keep func(meetings.Feed) bool) []meetings.Feed {
	defer s.lock()()
	out := []meetings.Feed{}
	for _, f := range s.data().feeds {
		if keep(f) {
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b meetings.Feed) int { return a.ID.Compare(b.ID) })
	return out
}

// FeedsOfChannel implements meetings.Store.
func (s *Store) FeedsOfChannel(_ context.Context, channelID uuid.UUID) ([]meetings.Feed, error) {
	return s.feeds(func(f meetings.Feed) bool { return f.ChannelID == channelID }), nil
}

// FeedsOfUser implements meetings.Store.
func (s *Store) FeedsOfUser(_ context.Context, tool meetings.Tool, user string) ([]meetings.Feed, error) {
	return s.feeds(func(f meetings.Feed) bool { return f.Tool == tool && f.RemoteUserID == user }), nil
}

// FeedsCreatedBy implements meetings.Store.
func (s *Store) FeedsCreatedBy(_ context.Context, creatorID uuid.UUID) ([]meetings.Feed, error) {
	return s.feeds(func(f meetings.Feed) bool { return f.CreatedBy == creatorID }), nil
}

// UpdateFeed implements meetings.Store.
func (s *Store) UpdateFeed(_ context.Context, f meetings.Feed) error {
	defer s.lock()()
	stored, ok := s.data().feeds[f.ID]
	if !ok {
		return meetings.ErrNotFound
	}
	stored.AssistantID, stored.AssistantKeyID, stored.MeetingID = f.AssistantID, f.AssistantKeyID, f.MeetingID
	s.data().feeds[f.ID] = stored
	return nil
}

// RefreshFeed implements meetings.Store.
func (s *Store) RefreshFeed(_ context.Context, id uuid.UUID, renew func(meetings.Feed) (*meetings.Feed, error)) (meetings.Feed, error) {
	defer s.lock()()
	f, ok := s.data().feeds[id]
	if !ok {
		return f, meetings.ErrNotFound
	}
	next, err := renew(f)
	if err != nil || next == nil {
		return f, err
	}
	f.Sealed, f.ExpiresAt, f.RefreshedAt, f.RefusedAt = next.Sealed, next.ExpiresAt, next.RefreshedAt, nil
	s.data().feeds[id] = f
	return f, nil
}

// DeleteFeed implements meetings.Store.
func (s *Store) DeleteFeed(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	if _, ok := s.data().feeds[id]; !ok {
		return meetings.ErrNotFound
	}
	delete(s.data().feeds, id)
	maps.DeleteFunc(s.data().imports, func(_ uuid.UUID, i meetings.Import) bool { return i.FeedID == id })
	return nil
}

// InsertImport implements meetings.Store: of a feed that exists, not yet
// attempted, updated when created.
func (s *Store) InsertImport(_ context.Context, i meetings.Import) (bool, error) {
	defer s.lock()()
	if _, ok := s.data().feeds[i.FeedID]; !ok {
		return false, errNoRow
	}
	for _, other := range s.data().imports {
		if other.FeedID == i.FeedID && other.MeetingID == i.MeetingID {
			return false, nil
		}
	}
	i.Attempts, i.Error, i.MessageID, i.Instance, i.UpdatedAt = 0, "", uuid.UUID{}, "", i.CreatedAt
	s.data().imports[i.ID] = i
	return true, nil
}

// ImportOf implements meetings.Store.
func (s *Store) ImportOf(_ context.Context, feedID uuid.UUID, meeting string) (meetings.Import, error) {
	defer s.lock()()
	for _, i := range s.data().imports {
		if i.FeedID == feedID && i.MeetingID == meeting {
			return i, nil
		}
	}
	return meetings.Import{}, meetings.ErrNotFound
}

// RequeueImport implements meetings.Store.
func (s *Store) RequeueImport(_ context.Context, id, keyID uuid.UUID, at time.Time) (bool, error) {
	defer s.lock()()
	i, ok := s.data().imports[id]
	if !ok || i.Status == meetings.ImportPending || i.Error == "" {
		return false, nil
	}
	i.Status, i.Attempts, i.Error, i.KeyID, i.NextAttemptAt, i.UpdatedAt = meetings.ImportPending, 0, "", keyID, &at, at
	s.data().imports[id] = i
	return true, nil
}

// ClaimDueImport implements meetings.Store.
func (s *Store) ClaimDueImport(_ context.Context, now, leaseUntil time.Time, messageID uuid.UUID) (meetings.Import, bool, error) {
	defer s.lock()()
	i, ok := claimDue(s.data().imports, importSlot, now, leaseUntil, messageID)
	return i, ok, nil
}

// FinishImport implements meetings.Store.
func (s *Store) FinishImport(_ context.Context, i meetings.Import, lease time.Time) error {
	defer s.lock()()
	return finish(s.data().imports, importSlot, i, lease)
}

// Imports implements meetings.Store.
func (s *Store) Imports(_ context.Context, feedID, before uuid.UUID, limit int) ([]meetings.Import, error) {
	defer s.lock()()
	out := []meetings.Import{}
	for _, i := range s.data().imports {
		if i.FeedID == feedID && i.ID.Compare(before) < 0 {
			out = append(out, i)
		}
	}
	slices.SortFunc(out, func(a, b meetings.Import) int { return b.ID.Compare(a.ID) })
	return out[:min(limit, len(out))], nil
}

// DeleteImportsBefore implements meetings.Store.
func (s *Store) DeleteImportsBefore(_ context.Context, t time.Time) (int64, error) {
	defer s.lock()()
	n := len(s.data().imports)
	maps.DeleteFunc(s.data().imports, func(_ uuid.UUID, i meetings.Import) bool {
		return i.CreatedAt.Before(t) && i.Status != meetings.ImportPending
	})
	return int64(n - len(s.data().imports)), nil
}

// RefuseFeed implements meetings.Store.
func (s *Store) RefuseFeed(_ context.Context, id uuid.UUID, at time.Time) error {
	defer s.lock()()
	if f, ok := s.data().feeds[id]; ok && f.RefusedAt == nil {
		f.RefusedAt = &at
		s.data().feeds[id] = f
	}
	return nil
}

// FeedsToRefresh implements meetings.Store.
func (s *Store) FeedsToRefresh(_ context.Context, t time.Time, limit int) ([]meetings.Feed, error) {
	due := s.feeds(func(f meetings.Feed) bool { return f.RefusedAt == nil && f.RefreshedAt.Before(t) })
	slices.SortFunc(due, func(a, b meetings.Feed) int { return a.RefreshedAt.Compare(b.RefreshedAt) })
	return due[:min(limit, len(due))], nil
}

// SetImportInstance implements meetings.Store; an import that is gone is
// no error, as the update then changes no row.
func (s *Store) SetImportInstance(_ context.Context, id uuid.UUID, instance string) error {
	defer s.lock()()
	i, ok := s.data().imports[id]
	if !ok {
		return nil
	}
	for _, other := range s.data().imports {
		if other.ID != id && other.FeedID == i.FeedID && other.Instance == instance {
			return meetings.ErrConflict
		}
	}
	i.Instance = instance
	s.data().imports[id] = i
	return nil
}
