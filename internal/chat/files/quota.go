// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package files

import (
	"context"
	"fmt"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// storedTTL is how long the workspace's total of stored bytes is used
// before it is summed again: the sum reads every file's row, too much
// for each upload, and a quota of a terabyte needs no exact count. This
// replica's own uploads are added in between. So the workspace quota is a
// bound, no exact limit: parallel uploads of several accounts, and those
// of other replicas until the total is summed again, each see the total
// as last read and may together store past it, by at most what they
// upload within one storedTTL.
const storedTTL = time.Minute

// storedTotal is the workspace's total of stored bytes as last read.
type storedTotal struct {
	mu    sync.Mutex
	bytes int64
	read  time.Time
	known bool
}

// uploadLimit is how large the caller's upload may be: the workspace's
// limit, or less when the storage quotas (WithQuota) leave less. A quota
// that is used up refuses the upload (ErrTooLarge). Uploads open at once
// count once stored, a few files at most (DefaultMaxUploadsPerCaller):
// it is read only while the upload holds its slot.
func (s *Service) uploadLimit(ctx context.Context, uploaderID uuid.UUID, limit int64) (int64, error) {
	if s.accountQuota > 0 {
		used, err := s.store.UploadedBytesOf(ctx, uploaderID)
		if err != nil {
			return 0, err
		}
		limit = min(limit, s.accountQuota-used)
	}
	if s.workspaceQuota > 0 {
		used, err := s.storedBytes(ctx)
		if err != nil {
			return 0, err
		}
		limit = min(limit, s.workspaceQuota-used)
	}
	if limit <= 0 {
		return 0, fmt.Errorf("%w: the storage quota is used up; delete files first", chat.ErrTooLarge)
	}
	return limit, nil
}

// storedBytes is the workspace's total, summed again once storedTTL has
// passed.
func (s *Service) storedBytes(ctx context.Context) (int64, error) {
	s.stored.mu.Lock()
	defer s.stored.mu.Unlock()
	now := s.k.Now()
	if s.stored.known && now.Sub(s.stored.read) < storedTTL {
		return s.stored.bytes, nil
	}
	n, err := s.store.StoredBytes(ctx)
	if err != nil {
		return 0, err
	}
	s.stored.bytes, s.stored.read, s.stored.known = n, now, true
	return n, nil
}

// addStored counts an upload this replica stored into the total.
func (s *Service) addStored(n int64) {
	s.stored.mu.Lock()
	defer s.stored.mu.Unlock()
	s.stored.bytes += n
}
