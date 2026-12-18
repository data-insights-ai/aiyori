// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package auditing

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/redact"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	kitauditpostgres "github.com/bds421/rho-kit/observability/auditlog/postgres/v2"
	kitauditlog "github.com/bds421/rho-kit/observability/v2/auditlog"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/data-insights-ai/aiyori/internal/app/migrations"
	"github.com/data-insights-ai/aiyori/internal/audit"
)

// cutLifetime is how long a signed cut may wait for audit-prune: long
// enough to copy it to the next command, short enough that an old one
// found later removes nothing (the chain has moved on by then anyway).
const cutLifetime = time.Hour

// Cut verifies the chain against the operator's anchor and prints
// the new head and the signed cut of the entries older than the retention
// period (docs/adr/0016-retention-and-personal-data.md). It runs in the
// api's container, which holds the chain keys and the cut's signing key
// but may not delete; audit-prune applies the cut.
func Cut(withDatabase Database, logger *slog.Logger, args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("audit-cut", flag.ContinueOnError)
	anchor := flags.String("anchor", "", "the head the last audit-verify or audit-cut printed")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *anchor == "" {
		return errors.New("audit-cut needs -anchor: run audit-verify first and keep the head it prints")
	}
	auditing, err := LoadConfig()
	if err != nil {
		return err
	}
	signer, err := cutSigner(config.MustGetSecret("AUDIT_CUT_SIGNING_KEY", ""))
	if err != nil {
		return err
	}
	cutKey, err := verifyingKey()
	if err != nil {
		return err
	}
	return withDatabase(func(db *pgxbackend.Pool) error {
		return cutChain(context.Background(), auditing.check(db.Pool(), logger, cutKey), signer, *anchor, stdout)
	})
}

// cutChain verifies the chain against anchor and prints its head and the
// cut, "cut none" when nothing is old enough.
func cutChain(ctx context.Context, c chainCheck, signer kitauditlog.CutSigner, anchor string, out io.Writer) error {
	head, v, err := c.verify(ctx, anchor)
	if err != nil {
		return err
	}
	now := c.now()
	cut, err := c.log.ComputeCut(ctx, v, now.Add(-c.Retention), now)
	if err != nil {
		return fmt.Errorf("compute the cut: %w", err)
	}
	text := "none"
	if cut.Events > 0 {
		if text, err = cut.Encode(signer); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(out, "head %s\ncut %s\n", head, text)
	return err
}

// Prune removes the entries a cut from audit-cut names, as the only
// login that may delete audit entries (aiyori_audit_retention, in a
// container of its own without the chain keys), and seals the record the
// next verification starts from.
func Prune(_ *slog.Logger, args []string, stdout io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: audit-prune <the cut audit-cut printed>")
	}
	verifier, err := cutVerifier(config.MustGetSecret("AUDIT_CUT_VERIFYING_KEY", ""))
	if err != nil {
		return err
	}
	var errs []error
	key := hexKey("AUDIT_RETENTION_KEY", config.MustGetSecret("AUDIT_RETENTION_KEY", ""), &errs)
	if err := errors.Join(errs...); err != nil {
		return err
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, config.MustGetSecret("DATABASE_URL", ""))
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer pool.Close()
	store := kitauditpostgres.New(pool, kitauditpostgres.WithSchema(migrations.AuditSchema))
	// The cut is kept in the transaction that applies it: a removal is
	// never without its signed cut.
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // after Commit a no-op
	var out strings.Builder
	if err := pruneChain(kitauditpostgres.WithTx(ctx, tx), store, sqlAudit{tx}, verifier, key, args[0], time.Now(), &out); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	_, err = io.WriteString(stdout, out.String())
	return err
}

// pruneChain applies the signed cut text to store, keeps it in kept, and
// prints how many entries it removed.
func pruneChain(
	ctx context.Context, store kitauditlog.RetentionStore, kept cutKeeper, verifier kitauditlog.CutVerifier, key []byte, text string, now time.Time, out io.Writer,
) error {
	cut, err := kitauditlog.DecodeCut(text, verifier, now, cutLifetime)
	if err != nil {
		return err
	}
	removed, err := store.ApplyCut(ctx, cut, key, audit.MinRetention, now)
	if err != nil {
		return fmt.Errorf("apply the cut: %w", err)
	}
	if removed > 0 {
		if err := kept.Keep(ctx, text); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(out, "removed %d\n", removed)
	return err
}

// cutSigner reads the Ed25519 private key (PKCS #8 PEM, secrets.sh) that
// signs cuts.
func cutSigner(text string) (kitauditlog.CutSigner, error) {
	private, err := cutPrivateKey(text)
	if err != nil {
		return nil, err
	}
	return kitauditlog.NewEd25519CutSigner(private)
}

func cutPrivateKey(text string) (ed25519.PrivateKey, error) {
	block, _ := pem.Decode([]byte(text))
	if block == nil {
		return nil, redact.Safe("AUDIT_CUT_SIGNING_KEY must be a PEM private key (secrets.sh creates it)")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	private, ok := key.(ed25519.PrivateKey)
	if err != nil || !ok {
		return nil, redact.Safe("AUDIT_CUT_SIGNING_KEY must be an Ed25519 private key")
	}
	return private, nil
}

// verifyingKey is the key audit-verify checks the kept cuts with:
// AUDIT_CUT_VERIFYING_KEY, or the public half of AUDIT_CUT_SIGNING_KEY
// in the api's container; nil without either.
func verifyingKey() (kitauditlog.CutVerifier, error) {
	if text := config.MustGetSecret("AUDIT_CUT_VERIFYING_KEY", ""); text != "" {
		return cutVerifier(text)
	}
	text := config.MustGetSecret("AUDIT_CUT_SIGNING_KEY", "")
	if text == "" {
		return nil, nil
	}
	private, err := cutPrivateKey(text)
	if err != nil {
		return nil, err
	}
	public, _ := private.Public().(ed25519.PublicKey)
	return kitauditlog.NewEd25519CutVerifier(public)
}

// cutVerifier reads the Ed25519 public key (PKIX PEM) that checks cuts.
func cutVerifier(text string) (kitauditlog.CutVerifier, error) {
	block, _ := pem.Decode([]byte(text))
	if block == nil {
		return nil, redact.Safe("AUDIT_CUT_VERIFYING_KEY must be a PEM public key (secrets.sh creates it)")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	public, ok := key.(ed25519.PublicKey)
	if err != nil || !ok {
		return nil, redact.Safe("AUDIT_CUT_VERIFYING_KEY must be an Ed25519 public key")
	}
	return kitauditlog.NewEd25519CutVerifier(public)
}
