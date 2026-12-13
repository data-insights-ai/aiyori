// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package previewstest is an in-memory previews.Store for tests.
package previewstest

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/previews"
)

// row is a link's preview as the table keeps it.
type row struct {
	chat.LinkPreview
	channelID, threadRootID uuid.UUID
	state                   previews.State
	attempts                int
	next                    *time.Time
}

type data struct {
	rows   map[uuid.UUID][]row // by message, by position
	events []chat.Event
}

func (d data) clone() data {
	out := data{rows: make(map[uuid.UUID][]row, len(d.rows)), events: slices.Clone(d.events)}
	for id, rows := range d.rows {
		out.rows[id] = slices.Clone(rows)
	}
	return out
}

// Store implements previews.Store in memory; InTx works on a copy that
// replaces the data only when fn succeeds.
type Store struct {
	mu   *sync.Mutex
	data *data
	inTx bool
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{mu: &sync.Mutex{}, data: &data{rows: map[uuid.UUID][]row{}}}
}

var _ previews.Store = (*Store)(nil)

func (s *Store) lock() func() {
	if s.inTx {
		return func() {}
	}
	s.mu.Lock()
	return s.mu.Unlock
}

// InTx implements previews.Store.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, previews.Store) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	working := s.data.clone()
	if err := fn(ctx, &Store{mu: s.mu, data: &working, inTx: true}); err != nil {
		return err
	}
	*s.data = working
	return nil
}

// Lock implements previews.Store: InTx holds the store's one lock already.
func (s *Store) Lock(context.Context, uuid.UUID) error {
	if !s.inTx {
		return errors.New("previewstest: Lock outside InTx")
	}
	return nil
}

// Replace implements previews.Store.
func (s *Store) Replace(_ context.Context, m previews.Message, links []string, at time.Time, fetch bool) error {
	defer s.lock()()
	old := s.data.rows[m.ID]
	rows := make([]row, len(links))
	for i, link := range links {
		rows[i] = row{URL: link, channelID: m.ChannelID, threadRootID: m.ThreadRootID, state: previews.Pending, next: &at}
		if !fetch {
			rows[i].state, rows[i].next = previews.Failed, nil
		}
		if k := slices.IndexFunc(old, func(r row) bool { return r.URL == link }); k >= 0 {
			rows[i] = old[k]
		}
		rows[i].Position = i
	}
	if len(rows) == 0 {
		delete(s.data.rows, m.ID)
		return nil
	}
	s.data.rows[m.ID] = rows
	return nil
}

// Claim implements previews.Store.
func (s *Store) Claim(_ context.Context, now, leaseUntil time.Time, busy []uuid.UUID) (previews.Due, bool, error) {
	defer s.lock()()
	var best *row
	var bestID uuid.UUID
	for id, rows := range s.data.rows {
		for i := range rows {
			r := &rows[i]
			if r.state == previews.Pending && !r.next.After(now) && !slices.Contains(busy, r.channelID) && (best == nil || r.next.Before(*best.next)) {
				best, bestID = r, id
			}
		}
	}
	if best == nil {
		return previews.Due{}, false, nil
	}
	best.attempts++
	best.next = &leaseUntil
	return previews.Due{
		MessageID: bestID, ChannelID: best.channelID, ThreadRootID: best.threadRootID, Position: best.Position, URL: best.URL,
		Attempts: best.attempts, Lease: leaseUntil,
	}, true, nil
}

// Finish implements previews.Store.
func (s *Store) Finish(_ context.Context, d previews.Due, state previews.State, preview chat.LinkPreview, next *time.Time) (bool, error) {
	defer s.lock()()
	rows := s.data.rows[d.MessageID]
	if d.Position >= len(rows) || rows[d.Position].state != previews.Pending || !rows[d.Position].next.Equal(d.Lease) {
		return false, nil
	}
	r := &rows[d.Position]
	r.state, r.next, r.Title, r.Description, r.SiteName = state, next, preview.Title, preview.Description, preview.SiteName
	return true, nil
}

// Remove implements previews.Store.
func (s *Store) Remove(_ context.Context, messageID uuid.UUID, position int) (bool, error) {
	defer s.lock()()
	rows := s.data.rows[messageID]
	if position >= len(rows) || rows[position].state == previews.Removed {
		return false, nil
	}
	r := &rows[position]
	r.state, r.next, r.Title, r.Description, r.SiteName = previews.Removed, nil, "", "", ""
	return true, nil
}

// Of implements previews.Store.
func (s *Store) Of(_ context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.LinkPreview, error) {
	defer s.lock()()
	out := map[uuid.UUID][]chat.LinkPreview{}
	for _, id := range ids {
		for _, r := range s.data.rows[id] {
			if r.state == previews.Ready {
				out[id] = append(out[id], r.LinkPreview)
			}
		}
	}
	return out, nil
}

// Emit implements previews.Store: in a transaction only.
func (s *Store) Emit(_ context.Context, e chat.Event) error {
	if !s.inTx {
		return moduletest.ErrOutsideTx
	}
	defer s.lock()()
	s.data.events = append(s.data.events, e)
	return nil
}

// States returns the state of each of a message's links, by position.
func (s *Store) States(messageID uuid.UUID) []previews.State {
	defer s.lock()()
	var out []previews.State
	for _, r := range s.data.rows[messageID] {
		out = append(out, r.state)
	}
	return out
}

// Events returns the events emitted since the last call and forgets them.
func (s *Store) Events() []chat.Event {
	defer s.lock()()
	out := s.data.events
	s.data.events = nil
	return out
}

// URLs returns a message's links, by position.
func (s *Store) URLs(messageID uuid.UUID) []string {
	defer s.lock()()
	var out []string
	for _, r := range s.data.rows[messageID] {
		out = append(out, r.URL)
	}
	return out
}
