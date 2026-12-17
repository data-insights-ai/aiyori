// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest

import (
	"context"
	"maps"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// InsertRejection implements memory.Store: a second one of an id keeps
// the first, as the table's ON CONFLICT does.
func (s *Store) InsertRejection(_ context.Context, r memory.Rejection) error {
	defer s.lock()()
	if s.data().rejections == nil {
		s.data().rejections = map[uuid.UUID]memory.Rejection{}
	}
	if _, ok := s.data().rejections[r.EntryID]; !ok {
		s.data().rejections[r.EntryID] = r
	}
	return nil
}

// Rejection implements memory.Store.
func (s *Store) Rejection(_ context.Context, entryID uuid.UUID) (memory.Rejection, error) {
	defer s.lock()()
	r, ok := s.data().rejections[entryID]
	if !ok {
		return memory.Rejection{}, memory.ErrNotFound
	}
	return r, nil
}

// ForgetRejections implements memory.Store.
func (s *Store) ForgetRejections(_ context.Context, before time.Time) error {
	defer s.lock()()
	maps.DeleteFunc(s.data().rejections, func(_ uuid.UUID, r memory.Rejection) bool { return r.At.Before(before) })
	return nil
}
