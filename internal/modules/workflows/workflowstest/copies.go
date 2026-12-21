// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"bytes"
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// InsertCopy implements workflows.Store, as postgres does: a copy of an
// id there already adds nothing, a name taken refuses it.
func (s *Store) InsertCopy(_ context.Context, c workflows.Copy) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := c.Workflow
	if s.index(w.ID) >= 0 {
		return false, nil
	}
	for _, o := range s.workflows {
		if holder(o) == holder(w) && o.Name == w.Name {
			return false, workflows.ErrNameTaken
		}
	}
	w.Version, w.UpdatedAt = 1, w.CreatedAt
	s.workflows = append(s.workflows, clone(w))
	if s.versions == nil {
		s.versions = map[uuid.UUID][]workflows.Version{}
	}
	s.versions[w.ID] = []workflows.Version{{Number: 1, Definition: bytes.Clone(w.Definition), CreatedBy: w.OwnerID, CreatedAt: w.CreatedAt}}
	s.setEnabler(w.ID, 1, w.OwnerID)
	if c.Confirmed {
		s.confirmations = append(s.confirmations, confirmation{workflowID: w.ID, version: 1, by: w.OwnerID})
	}
	if c.Place != (uuid.UUID{}) && w.AccountID != (uuid.UUID{}) {
		if s.places == nil {
			s.places = map[uuid.UUID][]uuid.UUID{}
		}
		s.places[w.AccountID] = append(s.places[w.AccountID], c.Place)
	}
	return true, nil
}
