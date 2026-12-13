// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package provision_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/provision"
)

// A cluster that serves a single-instance install has init.sql's logins
// under the groups' names, with that install's database and rights:
// Platform refuses each sign of it before it grants anything, so neither
// the administrator nor any instance gets that install's rights.
func TestPlatformRefusesASingleInstanceInstallsCluster(t *testing.T) {
	server := platformServer(t)
	super := conn(t, server)
	// The groups as Platform makes them, which the other tests leave in
	// the cluster; each case turns one into what an install has.
	for _, l := range []string{"migrate", "app", "work", "audit_retention"} {
		exec(t, super, "DO $$ BEGIN IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = '"+provision.Group(l)+"') THEN "+
			"CREATE ROLE "+provision.Group(l)+" NOLOGIN; END IF; END $$")
	}
	suffix := random(t)
	install := "legacy" + suffix
	cases := []struct {
		name       string
		set, unset []string
		inInstall  []string
	}{
		{name: "init.sql's login", set: []string{"ALTER ROLE aiyori_migrate LOGIN"}, unset: []string{"ALTER ROLE aiyori_migrate NOLOGIN"}},
		{name: "a password", set: []string{"ALTER ROLE aiyori_audit_retention PASSWORD 'x" + suffix + "'"},
			unset: []string{"ALTER ROLE aiyori_audit_retention PASSWORD NULL"}},
		{name: "a privilege", set: []string{"ALTER ROLE aiyori_work CREATEDB"}, unset: []string{"ALTER ROLE aiyori_work NOCREATEDB"}},
		{name: "a role it is a member of", set: []string{"GRANT pg_read_all_data TO aiyori_work"},
			unset: []string{"REVOKE pg_read_all_data FROM aiyori_work"}},
		{name: "a member of its own", set: []string{"CREATE ROLE intruder" + suffix + " LOGIN IN ROLE aiyori_app"},
			unset: []string{"DROP ROLE IF EXISTS intruder" + suffix}},
		{name: "a grant on another database", set: []string{"CREATE DATABASE other" + suffix, "GRANT CONNECT ON DATABASE other" + suffix + " TO aiyori_app"},
			unset: []string{"DROP DATABASE IF EXISTS other" + suffix + " WITH (FORCE)"}},
		{name: "the install's database", set: []string{"CREATE DATABASE " + install}, unset: []string{"DROP DATABASE IF EXISTS " + install + " WITH (FORCE)"},
			inInstall: []string{"CREATE SCHEMA legacy AUTHORIZATION aiyori_migrate", "CREATE TABLE legacy.t (id int)",
				"ALTER TABLE legacy.t OWNER TO aiyori_migrate", "GRANT USAGE ON SCHEMA legacy TO aiyori_app", "GRANT SELECT ON legacy.t TO aiyori_app"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			admin := "provisioner_" + random(t)
			exec(t, super, "CREATE ROLE "+admin+" LOGIN CREATEDB CREATEROLE")
			t.Cleanup(func() { cleanup(t, admin) })
			t.Cleanup(func() { atPlatform(c.unset...) })
			for _, s := range c.set {
				exec(t, super, s)
			}
			if len(c.inInstall) > 0 {
				db := conn(t, server+" dbname="+install)
				for _, s := range c.inInstall {
					exec(t, db, s)
				}
			}
			err := platform(t, server, super, admin)
			if err == nil || !strings.Contains(err.Error(), "single-instance install") {
				t.Fatalf("platform: %v", err)
			}
			if got := memberships(t, super, admin); len(got) > 0 {
				t.Errorf("the administrator was granted %v", got)
			}
		})
	}
}

// The platform's administrator can be rotated (RotateAdmin): the old one
// is gone, the instance it made stays online (its app login connects and
// takes aiyori_app at sign-in) before anything provisions it again, the
// new one provisions it, and rotating again changes nothing. A member the
// administrator added on its own is refused.
func TestTheAdministratorCanBeRotated(t *testing.T) {
	server := platformServer(t)
	super := conn(t, server)
	suffix := random(t)
	old, rotated, rogue, a := "provisioner_"+suffix, "provisioner_"+random(t), "rogue"+suffix, "acme"+suffix
	exec(t, super, "CREATE ROLE "+old+" LOGIN CREATEDB CREATEROLE")
	exec(t, super, "CREATE ROLE "+rotated+" LOGIN CREATEDB CREATEROLE")
	t.Cleanup(func() { cleanup(t, old, a); cleanup(t, rotated, a) })
	t.Cleanup(func() { atPlatform("DROP ROLE IF EXISTS " + rogue) })
	connectAs := func(user string) func(context.Context, string) (*pgx.Conn, error) {
		return func(ctx context.Context, database string) (*pgx.Conn, error) {
			return pgx.Connect(ctx, server+" user="+user+" dbname="+database)
		}
	}
	if err := platform(t, server, super, old); err != nil {
		t.Fatalf("platform with %s: %v", old, err)
	}
	if err := provision.Instance(t.Context(), conn(t, server+" user="+old+" dbname=postgres"), a, connectAs(old)); err != nil {
		t.Fatalf("provision %s as %s: %v", a, old, err)
	}
	for range 2 {
		if err := provision.RotateAdmin(t.Context(), super, old, rotated, connectAs("postgres")); err != nil {
			t.Fatalf("rotate from %s to %s: %v", old, rotated, err)
		}
	}
	var gone bool
	if err := super.QueryRow(t.Context(), "SELECT NOT EXISTS (SELECT FROM pg_roles WHERE rolname = $1)", old).Scan(&gone); err != nil || !gone {
		t.Errorf("%s is still there: %v", old, err)
	}
	var current string
	err := conn(t, server+" dbname="+a+" user="+provision.Login(a, "app")).QueryRow(t.Context(), "SELECT current_user").Scan(&current)
	if err != nil || current != "aiyori_app" {
		t.Fatalf("%s after the rotation: %q, %v; want aiyori_app", provision.Login(a, "app"), current, err)
	}
	var inRole bool
	err = super.QueryRow(t.Context(), "SELECT pg_has_role($1, $2, 'MEMBER')", provision.Login(a, "work"), a).Scan(&inRole)
	if err != nil || !inRole {
		t.Errorf("%s left its instance's role %s: %v", provision.Login(a, "work"), a, err)
	}
	asRotated := conn(t, server+" user="+rotated+" dbname=postgres")
	if err := provision.Instance(t.Context(), asRotated, a, connectAs(rotated)); err != nil {
		t.Fatalf("provision %s as %s: %v", a, rotated, err)
	}
	exec(t, asRotated, "CREATE ROLE "+rogue+" NOLOGIN")
	exec(t, asRotated, "GRANT aiyori_app TO "+rogue+" WITH ADMIN OPTION")
	err = platform(t, server, super, rotated)
	if err == nil || !strings.Contains(err.Error(), "has the member "+rogue) {
		t.Errorf("platform with a member the administrator added: %v", err)
	}
}

// Rotating away from a role that is not the platform's administrator is
// refused before anything changes: as the superuser, dropping a group
// would break every instance and dropping an instance's role or login
// would cut it off its database. The cluster's roles, memberships,
// owners and rights are the same after each refusal.
func TestRotatingRefusesWhatIsNotTheAdministrator(t *testing.T) {
	server := platformServer(t)
	super := conn(t, server)
	suffix := random(t)
	admin, rotated, plain, a := "provisioner_"+suffix, "provisioner_"+random(t), "operator_"+suffix, "acme"+suffix
	exec(t, super, "CREATE ROLE "+admin+" LOGIN CREATEDB CREATEROLE")
	exec(t, super, "CREATE ROLE "+rotated+" LOGIN CREATEDB CREATEROLE")
	exec(t, super, "CREATE ROLE "+plain+" LOGIN")
	t.Cleanup(func() { cleanup(t, admin, a); cleanup(t, rotated); atPlatform("DROP ROLE IF EXISTS " + plain) })
	if err := platform(t, server, super, admin); err != nil {
		t.Fatalf("platform: %v", err)
	}
	connectAs := func(user string) func(context.Context, string) (*pgx.Conn, error) {
		return func(ctx context.Context, database string) (*pgx.Conn, error) {
			return pgx.Connect(ctx, server+" user="+user+" dbname="+database)
		}
	}
	if err := provision.Instance(t.Context(), conn(t, server+" user="+admin+" dbname=postgres"), a, connectAs(admin)); err != nil {
		t.Fatalf("provision %s: %v", a, err)
	}
	before := clusterState(t, super)
	for _, old := range []string{"aiyori_app", provision.Login(a, "migrate"), a, plain, "postgres"} {
		err := provision.RotateAdmin(t.Context(), super, old, rotated, connectAs("postgres"))
		if err == nil || !strings.Contains(err.Error(), "is not the platform's administrator") {
			t.Errorf("rotate from %s: %v", old, err)
		}
		if after := clusterState(t, super); after != before {
			t.Errorf("rotate from %s changed the cluster:\n%s\nwas\n%s", old, after, before)
		}
	}
}

// Platform refuses an administrator that -rotate-admin would refuse
// later, so every administrator it accepts can be rotated away from, and
// it changes nothing.
func TestPlatformRefusesAnAdministratorItCouldNotRotate(t *testing.T) {
	server := platformServer(t)
	super := conn(t, server)
	suffix := random(t)
	named, login := "adm"+suffix, "zz"+suffix+"_app"
	for _, r := range []string{named, login} {
		exec(t, super, "CREATE ROLE "+r+" LOGIN CREATEDB CREATEROLE")
	}
	t.Cleanup(func() { atPlatform("DROP ROLE IF EXISTS "+named, "DROP ROLE IF EXISTS "+login) })
	before := clusterState(t, super)
	for _, admin := range []string{named, login, "aiyori_app", provision.Monitor, "postgres", "missing" + suffix} {
		err := platform(t, server, super, admin)
		if err == nil || !strings.Contains(err.Error(), "cannot be the platform's administrator") {
			t.Errorf("platform with %s: %v", admin, err)
		}
		if after := clusterState(t, super); after != before {
			t.Errorf("platform with %s changed the cluster", admin)
		}
	}
}

// clusterState is the cluster's roles, memberships, databases' owners and
// every role's dependencies (pg_shdepend), as text.
func clusterState(t *testing.T, super *pgx.Conn) string {
	t.Helper()
	var state string
	err := super.QueryRow(t.Context(), `SELECT concat_ws(E'\n',
  (SELECT string_agg(format('%s login=%s super=%s createrole=%s', rolname, rolcanlogin, rolsuper, rolcreaterole), E'\n' ORDER BY rolname) FROM pg_roles),
  (SELECT string_agg(format('%s in %s by %s admin=%s', m.rolname, g.rolname, gr.rolname, a.admin_option), E'\n' ORDER BY 1)
     FROM pg_auth_members a JOIN pg_roles g ON g.oid = a.roleid JOIN pg_roles m ON m.oid = a.member JOIN pg_roles gr ON gr.oid = a.grantor),
  (SELECT string_agg(format('%s owned by %s acl %s', datname, pg_get_userbyid(datdba), datacl), E'\n' ORDER BY datname) FROM pg_database),
  (SELECT string_agg(format('%s %s %s %s %s', dbid, classid, objid, refobjid::regrole, deptype), E'\n' ORDER BY 1) FROM pg_shdepend))`).Scan(&state)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func platform(t *testing.T, server string, super *pgx.Conn, admin string) error {
	t.Helper()
	return provision.Platform(t.Context(), super, admin, func(ctx context.Context, database string) (*pgx.Conn, error) {
		return pgx.Connect(ctx, server+" user=postgres dbname="+database)
	})
}

// memberships are the roles role is a member of.
func memberships(t *testing.T, super *pgx.Conn, role string) []string {
	t.Helper()
	var got []string
	err := super.QueryRow(t.Context(), `SELECT coalesce(array_agg(g.rolname::text), '{}') FROM pg_auth_members a
JOIN pg_roles g ON g.oid = a.roleid JOIN pg_roles m ON m.oid = a.member WHERE m.rolname = $1`, role).Scan(&got)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// atPlatform runs statements as the platform cluster's superuser, at a
// test's end, when its own connection may be gone.
func atPlatform(statements ...string) {
	ctx := context.Background()
	c, err := pgx.Connect(ctx, platformDSN())
	if err != nil {
		return
	}
	defer func() { _ = c.Close(ctx) }()
	for _, s := range statements {
		_, _ = c.Exec(ctx, s)
	}
}
