// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package auditing

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"time"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	kitauditpostgres "github.com/bds421/rho-kit/observability/auditlog/postgres/v2"
	kitauditlog "github.com/bds421/rho-kit/observability/v2/auditlog"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/data-insights-ai/aiyori/internal/app/migrations"
	"github.com/data-insights-ai/aiyori/internal/audit"
)

// Database runs fn on the api's database, as the api's role; app's
// one-shot roles connect it.
type Database func(fn func(*pgxbackend.Pool) error) error

// Verify checks the audit log's HMAC chain from the watermark of the
// last retention run (from its first entry before any) and prints its
// head, which the operator keeps outside the database and passes as
// -anchor next time: then entries removed from the end show too (ADR
// 0011, deploy/OPERATIONS.md).
func Verify(withDatabase Database, logger *slog.Logger, args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("audit-verify", flag.ContinueOnError)
	anchor := flags.String("anchor", "", "the head an earlier run printed")
	if err := flags.Parse(args); err != nil {
		return err
	}
	auditing, err := LoadConfig()
	if err != nil {
		return err
	}
	cutKey, err := verifyingKey()
	if err != nil {
		return err
	}
	return withDatabase(func(db *pgxbackend.Pool) error {
		check := auditing.check(db.Pool(), logger, cutKey)
		return verifyChain(context.Background(), check, *anchor, stdout)
	})
}

// retentionRecords reads the sealed record of what retention removed;
// rho-kit's stores implement it.
type retentionRecords interface {
	RetentionRecord(ctx context.Context, key []byte) (kitauditlog.RetentionRecord, error)
}

// chainCheck verifies the chain from what retention left of it.
type chainCheck struct {
	log          *kitauditlog.Logger
	records      retentionRecords
	checks       auditChecks
	cutKey       kitauditlog.CutVerifier
	RetentionKey []byte
	Retention    time.Duration
	now          func() time.Time
}

// check is the chain check of the audit log on pool; cutKey checks the
// kept cuts (nil without a cut key).
func (c Config) check(pool *pgxpool.Pool, logger *slog.Logger, cutKey kitauditlog.CutVerifier) chainCheck {
	store := kitauditpostgres.New(pool, kitauditpostgres.WithSchema(migrations.AuditSchema))
	return chainCheck{
		log: c.LogOn(store, logger), records: store, checks: sqlAudit{pool}, cutKey: cutKey,
		RetentionKey: c.RetentionKey, Retention: c.Retention, now: time.Now,
	}
}

// verification anchors a run at the sealed retention record and at
// anchor, the head an earlier run printed (empty for none), and checks
// that the record names a signed cut.
func (c chainCheck) verification(ctx context.Context, anchor string) (kitauditlog.Verification, error) {
	record, err := c.records.RetentionRecord(ctx, c.RetentionKey)
	if err != nil {
		return kitauditlog.Verification{}, err
	}
	if err := c.checkCut(ctx, record); err != nil {
		return kitauditlog.Verification{}, err
	}
	v := record.Verification(c.Retention, audit.MinRetention, c.now())
	if anchor != "" {
		if err := v.Anchor.UnmarshalText([]byte(anchor)); err != nil {
			return kitauditlog.Verification{}, fmt.Errorf("-anchor: %w", err)
		}
	}
	return v, nil
}

// verify returns the chain's head and the verification it passed.
func (c chainCheck) verify(ctx context.Context, anchor string) (string, kitauditlog.Verification, error) {
	v, err := c.verification(ctx, anchor)
	if err != nil {
		return "", v, err
	}
	head, err := c.log.Verify(ctx, v)
	if err != nil {
		return "", v, fmt.Errorf("the audit log does not verify: %w", err)
	}
	if err := c.checkWriters(ctx); err != nil {
		return "", v, err
	}
	text, err := head.MarshalText()
	return string(text), v, err
}

// verifyChain verifies the chain against anchor (empty for none) and
// prints the new head.
func verifyChain(ctx context.Context, c chainCheck, anchor string, out io.Writer) error {
	head, _, err := c.verify(ctx, anchor)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, head)
	return err
}
