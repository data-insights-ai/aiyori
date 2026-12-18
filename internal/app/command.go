// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package app is Aiyori's composition root. It reads the configuration,
// wires rho-kit and the modules together, and runs one role of the
// binary. It is the only package that imports module adapters.
package app

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	kitapp "github.com/bds421/rho-kit/app/v2"
	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/redact"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/security/v2/netutil"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/auditing"
	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/app/provision"
	"github.com/data-insights-ai/aiyori/internal/app/rekey"
	"github.com/data-insights-ai/aiyori/internal/app/settings"
	"github.com/data-insights-ai/aiyori/internal/module"
)

const coreUsage = `usage: aiyori <role> [flags]

roles:
  serve      run the HTTP API
  work       run the background jobs: answers of assistants, the attachment purge
  migrate    apply the database migrations, then exit
  provision  create an instance's logins and database on a shared PostgreSQL cluster: provision -instance <name> (ADMIN_DATABASE_URL)
  certs      issue and renew the internal workload certificates
  health     check the local service's readiness, or with --live that it answers (container probes)
  invite     print a one-time invitation link: invite -email ada@example.org -role admin [-once] [-mail]
  audit-verify  verify the audit log's chain and print its head: audit-verify -anchor <head>
  audit-cut     verify against the anchor and print the head and a signed cut of the expired entries: audit-cut -anchor <head>
  audit-prune   remove the entries a cut names (as the audit retention login): audit-prune <cut>
  rekey         re-wrap every sealed secret and token under the current SECRETS_KEK and AI keys' pair, after a rotation
  close-anonymous-polls  close every open anonymous poll, sealed and audited; a rollback runs it before the release before starts
`

// Main runs the role named by args[0] and exits the process.
func Main(args []string, version string, stderr io.Writer) {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage())
		os.Exit(2)
	}
	run, ok := roles(version, args[1:])[args[0]]
	if !ok {
		_, _ = fmt.Fprintf(stderr, "aiyori: unknown role %q\n\n%s", args[0], usage())
		os.Exit(2)
	}
	if quiet(args[0]) {
		// A developer's tool: no service log, only its error.
		if err := run(slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))); err != nil {
			_, _ = fmt.Fprintf(stderr, "aiyori %s: %v\n", args[0], err)
			os.Exit(1)
		}
		return
	}
	kitapp.Main(settings.ServiceName, version, run)
}

// quiet reports whether role is a module's quiet role (module.Command.Quiet).
func quiet(role string) bool {
	for _, m := range features.List() {
		if slices.ContainsFunc(m.Commands, func(c module.Command) bool { return c.Name == role && c.Quiet }) {
			return true
		}
	}
	return false
}

// roles are the binary's roles by name, given their flags, and the
// modules' own.
func roles(version string, flags []string) map[string]func(*slog.Logger) error {
	roles := map[string]func(*slog.Logger) error{
		"serve":                 func(logger *slog.Logger) error { return serve(logger, version) },
		"work":                  func(logger *slog.Logger) error { return work(logger, version) },
		"migrate":               migrate,
		"provision":             func(logger *slog.Logger) error { return provision.Run(logger, flags) },
		"health":                func(*slog.Logger) error { return checkHealth(flags) },
		"invite":                func(logger *slog.Logger) error { return invite(logger, flags, os.Stdout) },
		"audit-verify":          func(logger *slog.Logger) error { return auditing.Verify(withDatabase, logger, flags, os.Stdout) },
		"audit-cut":             func(logger *slog.Logger) error { return auditing.Cut(withDatabase, logger, flags, os.Stdout) },
		"audit-prune":           func(logger *slog.Logger) error { return auditing.Prune(logger, flags, os.Stdout) },
		"rekey":                 func(*slog.Logger) error { return rekey.Run(withDatabase, os.Stdout) },
		"close-anonymous-polls": func(logger *slog.Logger) error { return closeAnonymousPolls(withDatabase, logger, os.Stdout) },
		"certs":                 func(logger *slog.Logger) error { return certs(logger, flags) },
	}
	for _, m := range features.List() {
		for _, c := range m.Commands {
			roles[c.Name] = func(logger *slog.Logger) error { return moduleRole(logger, c, flags) }
		}
	}
	return roles
}

// usage lists the core's roles and every module's.
func usage() string {
	var b strings.Builder
	b.WriteString(coreUsage)
	for _, m := range features.List() {
		for _, c := range m.Commands {
			fmt.Fprintf(&b, "  %-13s %s\n", c.Name, c.Usage)
		}
	}
	return b.String()
}

// moduleRole runs a module's role on the core it is handed
// (module.CommandCore): none, the api's (apiRole) or the demo's.
func moduleRole(logger *slog.Logger, c module.Command, flags []string) error {
	ctx := context.Background()
	tools := module.MCPToolsOf(features.List())
	run := func(core module.CommandCore) error {
		core.MCPTools = tools
		return c.Run(ctx, &module.Env{}, core, flags)
	}
	switch {
	case c.Standalone || c.Quiet:
		return run(module.CommandCore{Logger: logger})
	case c.API:
		return apiRole(ctx, logger, run)
	}
	core, closePool, err := commandCore(ctx, logger)
	if err != nil {
		return err
	}
	defer closePool()
	return run(core)
}

// withDatabase runs fn on the api's database, as the api's role: its
// DATABASE_URL names no client certificate, so like serve it presents the
// workload certificate, or the database's (databaseCertificate).
func withDatabase(fn func(*pgxbackend.Pool) error) (err error) {
	tlsConfig := netutil.LoadTLS()
	certificates, err := netutil.NewFilesCertificateSource(tlsConfig)
	if err != nil {
		return redact.WrapSafe("workload certificate (TLS_CA_CERT, TLS_CERT, TLS_KEY)", err)
	}
	defer func() { err = errors.Join(err, certificates.Close()) }()
	databaseCert, releaseDatabaseCert, err := databaseCertificate(certificates, tlsConfig)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, releaseDatabaseCert()) }()
	db, err := pgxbackend.Connect(context.Background(), commandDatabase(config.MustGetSecret("DATABASE_URL", ""), databaseCert))
	if err != nil {
		return redact.WrapSafe("open database (DATABASE_URL)", err)
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	return fn(db)
}

// commandTimeout bounds a statement and a transaction of an operator's
// command on the api's login, in place of the login's minute and five
// minutes (deploy/compose/postgres/init.sql): audit-verify and audit-cut
// read the whole audit chain in one statement. The operator ends a
// command that hangs.
const commandTimeout = time.Hour

// commandSession lifts the login's statement and transaction timeouts to
// commandTimeout: the chain is read in one statement, its own transaction.
var commandSession = fmt.Sprintf("SET statement_timeout = '%[1]dmin'; SET transaction_timeout = '%[1]dmin'", int(commandTimeout.Minutes()))

// commandDatabase is the connection of a command to dsn, presenting the
// certificate cert gives, with commandTimeout on every connection.
func commandDatabase(dsn string, cert func() (*tls.Certificate, error)) pgxbackend.Config {
	lift := func(ctx context.Context, conn *pgx.Conn) (bool, error) {
		if _, err := conn.Exec(ctx, commandSession); err != nil {
			return false, fmt.Errorf("lift the statement and transaction timeouts: %w", err)
		}
		return true, nil
	}
	return pgxbackend.Config{DSN: dsn, ClientCertificate: cert, AfterEndTimeout: auditing.AfterEndTimeout, PrepareConn: lift}
}
