// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package emoji

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Imported is a custom emoji from an import: its name, its image and the
// type the importer detected from the image's bytes.
type Imported struct {
	Name        string
	ContentType string
	Image       []byte
	CreatedBy   uuid.UUID
}

// Import keeps an imported custom emoji under its name, with the checks
// of Add but none of the caller's: the imports module allows only admins.
// A name the workspace already has keeps its emoji and answers false, so
// an import that runs again adds nothing; images of a name taken
// meanwhile go with the purge if their delete fails.
func (s *Service) Import(ctx context.Context, in Imported) (bool, error) {
	if err := checkName(in.Name); err != nil {
		return false, err
	}
	switch _, err := s.p.Store.ByName(ctx, in.Name); {
	case err == nil:
		return false, nil
	case !errors.Is(err, chat.ErrNotFound):
		return false, err
	}
	if err := s.room(ctx, in.CreatedBy, false); err != nil {
		return false, err
	}
	_, err := s.keep(ctx, in.Name, in.ContentType, in.Image, in.CreatedBy, false)
	if errors.Is(err, chat.ErrConflict) { // added meanwhile under this name
		return false, nil
	}
	return err == nil, err
}
