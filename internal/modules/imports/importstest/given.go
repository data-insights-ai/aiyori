// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package importstest

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"
)

// GivenTo implements imports.Store.
func (s *Store) GivenTo(_ context.Context, messageID uuid.UUID) ([]imports.Given, error) {
	defer s.lock()()
	var out []imports.Given
	for k, of := range s.data().given {
		if k[0] == messageID {
			for _, g := range of {
				out = append(out, g)
			}
		}
	}
	return out, nil
}

// PutGiven implements imports.Store.
func (s *Store) PutGiven(_ context.Context, given []imports.Given) error {
	if len(given) == 0 {
		return nil // as the database's store, which writes nothing
	}
	defer s.lock()()
	s.data().writes++
	for _, g := range given {
		k := [2]uuid.UUID{g.MessageID, g.UserID}
		if s.data().given[k] == nil {
			s.data().given[k] = map[string]imports.Given{}
		}
		if _, ok := s.data().given[k][g.What]; !ok {
			s.data().given[k][g.What] = g
		}
	}
	return nil
}

// ForgetGiven implements imports.Store.
func (s *Store) ForgetGiven(_ context.Context, messageIDs []uuid.UUID) error {
	defer s.lock()()
	for k := range s.data().given {
		if slices.Contains(messageIDs, k[0]) {
			delete(s.data().given, k)
		}
	}
	return nil
}

// GivenMessages implements imports.Store.
func (s *Store) GivenMessages(_ context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	defer s.lock()()
	var ids []uuid.UUID
	for k := range s.data().given {
		if k[0].Compare(after) > 0 && !slices.Contains(ids, k[0]) {
			ids = append(ids, k[0])
		}
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return a.Compare(b) })
	return ids[:min(len(ids), limit)], nil
}
