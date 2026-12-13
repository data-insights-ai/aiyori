// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package transcripts

import (
	"context"
	"errors"
	"time"
)

// keep is how long the import log is kept.
const keep = 30 * 24 * time.Hour

// Work is one round of the module's worker (rho-kit's batchworker, woken
// when an import is queued): it imports the feeds' and the followed
// calls' due transcripts until fewer than a batch are left, renews the
// feeds' tokens before the tool lets them lapse and drops the finished
// imports older than keep.
func (s *Service) Work(ctx context.Context) error {
	errs := []error{drain(ctx, s.ImportDue), drain(ctx, s.ImportCallsDue)}
	errs = append(errs, s.feeds.RefreshFeeds(ctx))
	if _, err := s.Store.DeleteImportsBefore(ctx, s.Now().Add(-keep)); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// drain runs importDue until fewer than a batch were due.
func drain(ctx context.Context, importDue func(context.Context) (int, error)) error {
	for {
		n, err := importDue(ctx)
		if err != nil || n < importBatch || ctx.Err() != nil {
			return err
		}
	}
}
