// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workfiles

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/bds421/rho-kit/infra/v2/storage"
)

// blobPrefix is where the workspaces' bytes are in the blob store.
const blobPrefix = "assistant-workspaces/"

// orphanAge is how old left-over bytes must be before purge deletes them:
// far longer than one change takes from storing its bytes to committing
// its rows, so a change in progress is safe.
const orphanAge = time.Hour

// purgeBatch bounds the keys one query checks.
const purgeBatch = 500

// purge deletes the bytes under the workspaces' prefix stored before
// before that no file names: those of a change that ended between
// storing them and committing (a crash, a lost connection), and those a
// change replaced or a deletion left when deleting them failed. A store
// that cannot list is skipped. As the emoji module's purge, it reads the
// rows after the listing, so a key listed is either named by a row read
// here or was left over before.
func (s *Service) purge(ctx context.Context, before time.Time) (int, error) {
	lister, ok := s.p.Blobs.(storage.Lister)
	if !ok {
		return 0, nil
	}
	var old []string
	for info, err := range lister.List(ctx, blobPrefix, storage.ListOptions{}) {
		if err != nil {
			return 0, fmt.Errorf("list the workspaces' bytes: %w", err)
		}
		if !info.ModTime.IsZero() && info.ModTime.Before(before) {
			old = append(old, info.Key)
		}
	}
	removed := 0
	var failed []error
	for batch := range slices.Chunk(old, purgeBatch) {
		named, err := s.p.Store.Named(ctx, batch)
		if err != nil {
			return removed, err
		}
		kept := map[string]bool{}
		for _, key := range named {
			kept[key] = true
		}
		for _, key := range batch {
			if kept[key] {
				continue
			}
			if err := s.p.Blobs.Delete(ctx, key); err != nil {
				failed = append(failed, err)
				continue
			}
			removed++
		}
	}
	return removed, errors.Join(failed...)
}
