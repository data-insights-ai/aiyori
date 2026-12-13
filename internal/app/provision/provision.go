// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package provision prepares an instance's database on a PostgreSQL
// cluster that many instances share (ADR 0034), as init.sql does on a
// Compose host's own server. Logins are global in a cluster and the
// migrations grant to fixed names, so the cluster holds the four groups
// aiyori_migrate, aiyori_app, aiyori_work and aiyori_audit_retention,
// which cannot log in, and each instance logins of its own that take
// their group at sign-in: the schema, its grants and the current_user
// checks of the migrations stay those of Compose. Each instance's logins
// are members of a role named after its database, the only one that may
// connect to it (pg_hba.conf: samerole).
//
// Platform runs once per cluster as its superuser; Instance runs before
// every deploy as an administrator with CREATEDB and CREATEROLE, never as
// a superuser, and changes nothing that is in place.
package provision

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Template is the database every instance's is copied from when the
// cluster has it: pgvector in its schema, created by the superuser
// (Platform), for a cluster whose administrator may not create it.
const Template = "aiyori_template"

// logins are the workloads' logins, each named after its group without
// the prefix: <instance>_app takes aiyori_app.
var logins = []string{"migrate", "app", "work", "audit_retention"}

// Monitor is the login of the platform's postgres-exporter, one per
// cluster in the platform's namespace (ADR 0034). pg_monitor shows every
// instance's sessions and statements, so no instance has such a login;
// the exporter reads them, and exports no statement's text.
const Monitor = "aiyori_monitor"

// monitor creates the platform exporter's login as init.sql does on a
// Compose host.
func monitor(ctx context.Context, db *pgx.Conn) error {
	if err := role(ctx, db, Monitor, "LOGIN"); err != nil {
		return err
	}
	for _, s := range []string{
		"GRANT pg_monitor TO " + ident(Monitor),
		"ALTER ROLE " + ident(Monitor) + " SET statement_timeout = '10s'",
	} {
		if _, err := db.Exec(ctx, s); err != nil {
			return fmt.Errorf("provision: %s: %w", s, err)
		}
	}
	return nil
}

// settings are each login's session settings: those init.sql gives the
// Compose host's logins (provision_test.go keeps them equal), and the
// group it takes at sign-in.
var settings = map[string][]string{
	"app":             {"statement_timeout = '60s'", "transaction_timeout = '5min'", "idle_in_transaction_session_timeout = '30s'"},
	"work":            {"statement_timeout = '15min'", "transaction_timeout = '20min'", "idle_in_transaction_session_timeout = '30s'"},
	"audit_retention": {"statement_timeout = '15min'", "transaction_timeout = '30min'", "idle_in_transaction_session_timeout = '30s'"},
}

// name is an instance's database and role: lower-case letters and digits.
// Its logins are <instance>_<workload>, so without an underscore in a
// name no instance's role or login can be another instance's.
var name = regexp.MustCompile(`^[a-z][a-z0-9]{0,30}$`)

// Group is the cluster-wide group a workload's login takes.
func Group(login string) string { return "aiyori_" + login }

// Login is the instance's login of the workload login (migrate, app,
// work, audit_retention).
func Login(instance, login string) string { return instance + "_" + login }

// CheckName refuses an instance name that is not lower-case letters and
// digits or that a cluster uses for something else.
func CheckName(instance string) error {
	// platform and monitoring would take the platform's namespaces
	// (aiyori-platform, aiyori-monitoring).
	if !name.MatchString(instance) || strings.HasPrefix(instance, "aiyori") || strings.HasPrefix(instance, "template") ||
		slices.Contains([]string{"postgres", "platform", "monitoring"}, instance) {
		return fmt.Errorf("provision: instance %q: want lower-case letters and digits, at most 31, "+
			"starting with a letter, not postgres, platform, monitoring, template* or aiyori*", instance)
	}
	return nil
}

// Platform prepares the cluster once, as its superuser on db: the groups,
// the administrator's right to grant them, and Template with pgvector in
// its schema pgvector, which only the groups that use it may use, as
// init.sql makes it. It refuses an administrator it could not rotate away
// from (checkNewAdmin) and the cluster of a single-instance install
// (checkGroups). connect opens a database of the same cluster as the
// same user.
func Platform(ctx context.Context, db *pgx.Conn, admin string, connect func(ctx context.Context, database string) (*pgx.Conn, error)) error {
	if err := checkNewAdmin(ctx, db, admin); err != nil {
		return err
	}
	if err := groups(ctx, db, admin); err != nil {
		return err
	}
	for _, l := range logins {
		if _, err := db.Exec(ctx, fmt.Sprintf("GRANT %s TO %s WITH ADMIN OPTION", ident(Group(l)), ident(admin))); err != nil {
			return fmt.Errorf("provision: grant %s to %s: %w", Group(l), admin, err)
		}
	}
	if err := monitor(ctx, db); err != nil {
		return err
	}
	exists, err := databaseExists(ctx, db, Template)
	if err != nil {
		return err
	}
	if !exists {
		if _, err := db.Exec(ctx, "CREATE DATABASE "+ident(Template)+" IS_TEMPLATE true"); err != nil {
			return fmt.Errorf("provision: create %s: %w", Template, err)
		}
	}
	tmpl, err := connect(ctx, Template)
	if err != nil {
		return err
	}
	defer func() { _ = tmpl.Close(context.Background()) }()
	_, err = tmpl.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS pgvector;
CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA pgvector;
REVOKE ALL ON SCHEMA pgvector FROM PUBLIC;
GRANT USAGE ON SCHEMA pgvector TO aiyori_migrate, aiyori_app`)
	if err != nil {
		return fmt.Errorf("provision: pgvector in %s: %w", Template, err)
	}
	return nil
}

// Reset drops the instance's database for the restore of its backup, as
// the administrator, only when it is the instance's own: Instance then
// provisions it empty. Its role and logins stay (drop).
func Reset(ctx context.Context, db *pgx.Conn, instance string) error {
	if err := CheckName(instance); err != nil {
		return err
	}
	if err := checkOwn(ctx, db, instance); err != nil {
		return err
	}
	return drop(ctx, db, instance)
}

// Instance creates or completes the instance's role, logins, settings and
// database on db, as the administrator; connect opens the instance's
// database as the same administrator.
func Instance(ctx context.Context, db *pgx.Conn, instance string, connect func(ctx context.Context, database string) (*pgx.Conn, error)) error {
	if err := CheckName(instance); err != nil {
		return err
	}
	if err := checkOwn(ctx, db, instance); err != nil {
		return err
	}
	if err := roles(ctx, db, instance); err != nil {
		return err
	}
	if err := database(ctx, db, instance); err != nil {
		return err
	}
	own, err := connect(ctx, instance)
	if err != nil {
		return err
	}
	defer func() { _ = own.Close(context.Background()) }()
	return schemas(ctx, own, instance)
}

// groups creates the four groups where the cluster lacks them, after
// checkGroups found those it has to be the platform's; admin is the
// administrator Platform lets grant them.
func groups(ctx context.Context, db *pgx.Conn, admin string) error {
	if err := checkGroups(ctx, db, admin); err != nil {
		return err
	}
	for _, l := range logins {
		if err := role(ctx, db, Group(l), "NOLOGIN"); err != nil {
			return err
		}
	}
	return nil
}

// roles creates the instance's role and logins and gives each login its
// group, the instance's role, its settings and the group at sign-in
// (ALTER ROLE … SET role). The administrator becomes a member of each
// login: of the migrate login, which owns the database, to act for it,
// and of every login to end its sessions before a reset (drop). That adds
// no right in the database, where it already acts as the owner.
func roles(ctx context.Context, db *pgx.Conn, instance string) error {
	if err := groups(ctx, db, ""); err != nil {
		return err
	}
	if err := role(ctx, db, instance, "NOLOGIN"); err != nil {
		return err
	}
	for _, l := range logins {
		login := Login(instance, l)
		if err := role(ctx, db, login, "LOGIN"); err != nil {
			return err
		}
		statements := []string{
			fmt.Sprintf("GRANT %s TO %s", ident(instance), ident(login)),
			fmt.Sprintf("GRANT %s TO %s", ident(Group(l)), ident(login)),
			fmt.Sprintf("ALTER ROLE %s SET role = %s", ident(login), literal(Group(l))),
		}
		for _, s := range settings[l] {
			statements = append(statements, fmt.Sprintf("ALTER ROLE %s SET %s", ident(login), s))
		}
		for _, s := range statements {
			if _, err := db.Exec(ctx, s); err != nil {
				return fmt.Errorf("provision: %s: %w", s, err)
			}
		}
	}
	for _, l := range logins {
		if _, err := db.Exec(ctx, "GRANT "+ident(Login(instance, l))+" TO CURRENT_USER"); err != nil {
			return fmt.Errorf("provision: act for %s: %w", Login(instance, l), err)
		}
	}
	return nil
}

// database creates the instance's database owned by its migrate login,
// from Template when the cluster has it, and lets only the instance's
// role connect. The groups make temporary tables there as PUBLIC may on
// Compose (the migrations do): a login takes its group at sign-in, and only
// the instance's logins get in. aiyori_migrate, the role its migrations
// run as, creates the schemas. The administrator may connect and create,
// to provision again. A reset that failed halfway left the database closed
// to connections, so this opens it again.
func database(ctx context.Context, db *pgx.Conn, instance string) error {
	exists, err := databaseExists(ctx, db, instance)
	if err != nil {
		return err
	}
	if !exists {
		hasTemplate, err := databaseExists(ctx, db, Template)
		if err != nil {
			return err
		}
		create := "CREATE DATABASE " + ident(instance) + " OWNER " + ident(Login(instance, "migrate"))
		if hasTemplate {
			create += " TEMPLATE " + ident(Template)
		}
		if _, err := db.Exec(ctx, create); err != nil {
			return fmt.Errorf("provision: %s: %w", create, err)
		}
	}
	d := ident(instance)
	_, err = db.Exec(ctx, "ALTER DATABASE "+d+" ALLOW_CONNECTIONS true; REVOKE ALL ON DATABASE "+d+" FROM PUBLIC; "+
		"GRANT CONNECT ON DATABASE "+d+" TO "+ident(instance)+", CURRENT_USER; "+
		"GRANT TEMPORARY ON DATABASE "+d+" TO aiyori_migrate, aiyori_app, aiyori_work, aiyori_audit_retention; "+
		"GRANT CREATE ON DATABASE "+d+" TO aiyori_migrate, CURRENT_USER")
	if err != nil {
		return fmt.Errorf("provision: rights on database %s: %w", instance, err)
	}
	return nil
}

// errNoPgvector names the cluster's step when the administrator may not
// create pgvector.
var errNoPgvector = errors.New("provision: the administrator may not create pgvector; run `aiyori provision -platform` once " +
	"as the cluster's superuser (deploy/OPERATIONS.md, Many instances on one platform), then create the database again")

// schemas, in the instance's database: the schema public belongs to
// aiyori_migrate, as the migrations expect of its owner, and pgvector is
// in its schema, from Template or created here.
func schemas(ctx context.Context, db *pgx.Conn, instance string) error {
	var owner string
	if err := db.QueryRow(ctx, "SELECT nspowner::regrole::text FROM pg_namespace WHERE nspname = 'public'").Scan(&owner); err != nil {
		return fmt.Errorf("provision: owner of public: %w", err)
	}
	if owner != Group("migrate") {
		_, err := db.Exec(ctx, "SET ROLE "+ident(Login(instance, "migrate"))+"; ALTER SCHEMA public OWNER TO aiyori_migrate; RESET ROLE")
		if err != nil {
			return fmt.Errorf("provision: schema public: %w", err)
		}
	}
	var vector bool
	if err := db.QueryRow(ctx, "SELECT EXISTS (SELECT FROM pg_extension WHERE extname = 'vector')").Scan(&vector); err != nil {
		return fmt.Errorf("provision: pgvector: %w", err)
	}
	if vector {
		return nil
	}
	_, err := db.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS pgvector; CREATE EXTENSION vector WITH SCHEMA pgvector")
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "42501" {
		return errNoPgvector
	}
	if err != nil {
		return fmt.Errorf("provision: pgvector: %w", err)
	}
	_, err = db.Exec(ctx, "REVOKE ALL ON SCHEMA pgvector FROM PUBLIC; GRANT USAGE ON SCHEMA pgvector TO aiyori_migrate, aiyori_app")
	if err != nil {
		return fmt.Errorf("provision: rights on pgvector: %w", err)
	}
	return nil
}

// role creates the role with the attribute where the cluster lacks it.
func role(ctx context.Context, db *pgx.Conn, name, attribute string) error {
	var exists bool
	if err := db.QueryRow(ctx, "SELECT EXISTS (SELECT FROM pg_roles WHERE rolname = $1)", name).Scan(&exists); err != nil {
		return fmt.Errorf("provision: role %s: %w", name, err)
	}
	if exists {
		return nil
	}
	if _, err := db.Exec(ctx, "CREATE ROLE "+ident(name)+" "+attribute); err != nil {
		return fmt.Errorf("provision: create role %s: %w", name, err)
	}
	return nil
}

func databaseExists(ctx context.Context, db *pgx.Conn, name string) (bool, error) {
	var exists bool
	if err := db.QueryRow(ctx, "SELECT EXISTS (SELECT FROM pg_database WHERE datname = $1)", name).Scan(&exists); err != nil {
		return false, fmt.Errorf("provision: database %s: %w", name, err)
	}
	return exists, nil
}

func ident(s string) string { return pgx.Identifier{s}.Sanitize() }

func literal(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
