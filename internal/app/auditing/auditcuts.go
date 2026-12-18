// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package auditing

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bds421/rho-kit/core/v2/redact"
	kitauditlog "github.com/bds421/rho-kit/observability/v2/auditlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/audit"
)

// What audit-verify checks beyond rho-kit's chain (ADR 0011): that the
// retention record's watermark is a cut audit-cut signed, which the login
// that deletes cannot make, and that every entry was written by a login
// that may write one.

// keptCutLifetime is how old a kept cut may be when audit-verify checks
// its signature: any age, since it was checked when applied and only its
// signature and fields matter now.
const keptCutLifetime = 100 * 365 * 24 * time.Hour

// maxKeptCuts bounds how many of the newest kept cuts audit-verify reads;
// the record's is the newest unless someone added rows that are no cut.
const maxKeptCuts = 1000

// cutKeeper keeps a cut audit-prune applied, in its transaction.
type cutKeeper interface {
	Keep(ctx context.Context, cut string) error
}

// auditChecks reads what audit-verify checks in the database.
type auditChecks interface {
	// Cuts are the kept cuts, newest first.
	Cuts(ctx context.Context) ([]string, error)
	// Uncut are the watermarks of records from before cuts were kept.
	Uncut(ctx context.Context) ([][]byte, error)
	// UnknownWriters counts the entries no login that may write one wrote.
	UnknownWriters(ctx context.Context) (int64, error)
}

// querier is a pgx pool or transaction.
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// sqlAudit is auditChecks and cutKeeper on the audit schema.
type sqlAudit struct{ db querier }

func (s sqlAudit) Keep(ctx context.Context, cut string) error {
	if _, err := s.db.Exec(ctx, "INSERT INTO audit.audit_log_cuts (cut) VALUES ($1)", cut); err != nil {
		return fmt.Errorf("keep the cut: %w", err)
	}
	return nil
}

func (s sqlAudit) Cuts(ctx context.Context) ([]string, error) {
	rows, err := s.db.Query(ctx, "SELECT cut FROM audit.audit_log_cuts ORDER BY applied_at DESC LIMIT $1", maxKeptCuts)
	if err != nil {
		return nil, fmt.Errorf("read the kept cuts: %w", err)
	}
	cuts, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("read the kept cuts: %w", err)
	}
	return cuts, nil
}

// UnknownWriters: written_by is set by a trigger to the inserting login
// (migration audit/00002); an empty one is an entry from before it. The work role
// wrote entries only until it handed them over (audit/00004 keeps the
// last one's sequence); one of it after that, or with a client address,
// counts.
func (s sqlAudit) UnknownWriters(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRow(ctx, `SELECT count(*) FROM audit.audit_log_events
WHERE written_by NOT IN ('', 'aiyori_app', 'aiyori_work')
   OR (written_by = 'aiyori_work' AND (ip_address <> '' OR seq > (SELECT seq FROM audit.work_wrote_until)))`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("read the entries' writers: %w", err)
	}
	return n, nil
}

// checkWriters fails when an entry was written by a login that may not
// write one, or by the work role after it handed its entries over or with
// a client address.
func (c chainCheck) checkWriters(ctx context.Context) error {
	n, err := c.checks.UnknownWriters(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("the audit log holds %d entries written by a login other than the api, or by the work role after v0.3.0 or with a client address", n)
	}
	return nil
}

// checkCut fails when retention removed entries no signed cut named, or
// with less than the minimum retention. A record without a cut passes
// only while it names the watermark the migration that began keeping
// cuts found (Uncut), which the login that deletes cannot add to.
func (c chainCheck) checkCut(ctx context.Context, record kitauditlog.RetentionRecord) error {
	if record.IsZero() {
		return nil
	}
	uncut, err := c.checks.Uncut(ctx)
	if err != nil {
		return err
	}
	for _, w := range uncut {
		if bytes.Equal(w, record.Watermark) {
			return nil
		}
	}
	cuts, err := c.checks.Cuts(ctx)
	if err != nil {
		return err
	}
	if c.cutKey == nil {
		return redact.Safe("audit-verify needs AUDIT_CUT_VERIFYING_KEY or AUDIT_CUT_SIGNING_KEY to check the kept cuts")
	}
	for _, text := range cuts {
		// A row that is no cut audit-cut signed is ignored: the login
		// that adds them cannot sign one.
		cut, err := kitauditlog.DecodeCut(text, c.cutKey, c.now(), keptCutLifetime)
		if err != nil || !bytes.Equal(cut.Watermark, record.Watermark) {
			continue
		}
		if cut.IssuedAt.Sub(cut.Before) < audit.MinRetention || record.PrunedBefore.After(cut.Before) ||
			record.PrunedAt.Sub(cut.Before) < audit.MinRetention {
			return errors.New("the audit log's retention record removed entries younger than the minimum retention")
		}
		return nil
	}
	return errors.New("the audit log's retention record names no cut audit-cut signed: entries were removed outside retention")
}

// Uncut: audit_log_uncut is written by the migration alone (audit/00003).
func (s sqlAudit) Uncut(ctx context.Context) ([][]byte, error) {
	rows, err := s.db.Query(ctx, "SELECT watermark FROM audit.audit_log_uncut")
	if err != nil {
		return nil, fmt.Errorf("read the uncut watermarks: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	if err != nil {
		return nil, fmt.Errorf("read the uncut watermarks: %w", err)
	}
	return out, nil
}
