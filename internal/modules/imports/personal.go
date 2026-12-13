// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package imports

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"
)

// What compliance asks of the module (docs/adr/0016-retention-and-personal-data.md).
// None checks a caller; compliance does.

// ImportedAs lists the accounts in other systems an account was imported
// from: their key there (a Mattermost username) and the import, for the
// person's export.
func (s *Service) ImportedAs(ctx context.Context, userID uuid.UUID) ([]Object, error) {
	all, err := s.p.Store.ObjectsOf(ctx, userID)
	// The records of settings brought over are bookkeeping of what came
	// from another system, not data about the person: the export lists
	// the username they were imported as.
	return slices.DeleteFunc(all, func(o Object) bool { return o.Kind == KindSettings }), err
}

// EraseMember forgets a deleted account: its keys in other systems, so a
// later import makes a new account for that username, and its name on the
// imports it made.
func (s *Service) EraseMember(ctx context.Context, userID uuid.UUID) error {
	return errors.Join(s.p.Store.ForgetTarget(ctx, userID), s.p.Store.ForgetCreator(ctx, userID))
}

// ExpireArchives deletes the archives of imports that did not finish
// within ArchiveDays and marks them expired; a running one that went
// quiet counts too. It returns how many it deleted.
func (s *Service) ExpireArchives(ctx context.Context, now time.Time) (int, error) {
	runs, err := s.p.Store.ArchivesBefore(ctx, since(now, s.settings.ArchiveDays))
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range runs {
		if r.State.busy() && !s.stalled(r) {
			continue
		}
		if err := s.Fail(ctx, r, FailureExpired); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// since is how long ago t was, for the sweep.
func since(now time.Time, days int) time.Time { return now.AddDate(0, 0, -days) }
