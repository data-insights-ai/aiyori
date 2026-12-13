// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package emoji

import (
	"context"
	"fmt"
	"uuid"
)

// AddedBy lists the custom emoji a person added, for their export. It
// checks no caller; compliance does
// (docs/adr/0016-retention-and-personal-data.md).
func (s *Service) AddedBy(ctx context.Context, userID uuid.UUID) ([]CustomEmoji, error) {
	list, err := s.p.Store.By(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("read custom emoji: %w", err)
	}
	return list, nil
}

// EraseVisitor deletes the custom emoji a demo visitor added, which a
// workspace's people leave to the workspace, and their images. It may run
// again; it checks no caller.
func (s *Service) EraseVisitor(ctx context.Context, visitorID uuid.UUID) error {
	added, err := s.p.Store.By(ctx, visitorID)
	if err != nil || len(added) == 0 {
		return err
	}
	return s.remove(ctx, added)
}
