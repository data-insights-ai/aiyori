// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package emoji

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bds421/rho-kit/infra/v2/storage"
)

// Purge removes images under prefix stored before before that no custom
// emoji names: those of a delete whose blob removal failed after the
// commit, and those of an add that ended between storing them and
// inserting the row. The age keeps an add in progress safe. A store that
// cannot list is skipped.
func (s *Service) Purge(ctx context.Context, before time.Time) (int, error) {
	lister, ok := s.p.Blobs.(storage.Lister)
	if !ok {
		return 0, nil
	}
	var old []string
	for info, err := range lister.List(ctx, prefix, storage.ListOptions{}) {
		if err != nil {
			return 0, fmt.Errorf("list the emoji images: %w", err)
		}
		if !info.ModTime.IsZero() && info.ModTime.Before(before) {
			old = append(old, info.Key)
		}
	}
	if len(old) == 0 {
		return 0, nil
	}
	// Read the rows after the listing, so an image listed is either named
	// by a row read here or was orphaned before.
	kept, err := s.imageKeys(ctx)
	if err != nil {
		return 0, err
	}
	removed := 0
	var failed []error
	for _, key := range old {
		if kept[key] {
			continue
		}
		if err := s.p.Blobs.Delete(ctx, key); err != nil {
			failed = append(failed, fmt.Errorf("delete the emoji image %s: %w", strings.TrimPrefix(key, prefix), err))
			continue
		}
		removed++
	}
	return removed, errors.Join(failed...)
}

// imageKeys are the keys of every custom emoji's images.
func (s *Service) imageKeys(ctx context.Context) (map[string]bool, error) {
	emoji, err := s.p.Store.List(ctx)
	if err != nil {
		return nil, err
	}
	kept := make(map[string]bool, 2*len(emoji))
	for _, e := range emoji {
		kept[e.BlobKey(false)] = true
		kept[e.BlobKey(true)] = true
	}
	return kept, nil
}
