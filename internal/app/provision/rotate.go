// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package provision

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// RotateAdmin hands the platform from the administrator old to admin, as
// the cluster's superuser on db, without taking an instance offline.
// PostgreSQL lets only the administrator who created an instance's role
// and logins grant them, and DROP OWNED BY revokes every membership the
// old one granted: each login's in the instance's role (pg_hba.conf:
// samerole) and in its group (its role at sign-in). So, after Platform
// for admin, for every instance the superuser grants admin its role and
// logins WITH ADMIN OPTION and grants each login's memberships again with
// admin as their grantor; only then does the old administrator's
// ownership move to admin and the old one go. It refuses an old that is
// not the platform's administrator before it changes anything
// (checkOldAdmin), and runs again without change once old is gone.
func RotateAdmin(ctx context.Context, db *pgx.Conn, old, admin string, connect func(ctx context.Context, database string) (*pgx.Conn, error)) error {
	if old == "" || old == admin {
		return errors.New("provision: rotate the administrator to another one")
	}
	if err := checkOldAdmin(ctx, db, old); err != nil {
		return err
	}
	if err := Platform(ctx, db, admin, connect); err != nil {
		return err
	}
	instances, err := instancesOn(ctx, db)
	if err != nil {
		return err
	}
	for _, instance := range instances {
		if err := checkOwnAs(ctx, db, instance, []string{old, admin}); err != nil {
			return err
		}
		if err := handOver(ctx, db, instance, admin); err != nil {
			return err
		}
	}
	r, err := readRole(ctx, db, old)
	if err != nil || !r.exists {
		return err
	}
	if err := reassign(ctx, db, old, admin); err != nil {
		return err
	}
	for _, instance := range instances {
		if err := reassignIn(ctx, db, instance, old, admin, connect); err != nil {
			return err
		}
	}
	if _, err := db.Exec(ctx, "DROP ROLE "+ident(old)); err != nil {
		return fmt.Errorf("provision: drop %s: %w", old, err)
	}
	return nil
}

// instancesOn are the instances on the cluster: a role of an instance's
// name that cannot log in and has a migrate login.
func instancesOn(ctx context.Context, db *pgx.Conn) ([]string, error) {
	rows, err := db.Query(ctx, `SELECT r.rolname::text FROM pg_roles r WHERE NOT r.rolcanlogin
AND EXISTS (SELECT FROM pg_roles m WHERE m.rolname = r.rolname || '_migrate') ORDER BY 1`)
	if err != nil {
		return nil, fmt.Errorf("provision: instances: %w", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("provision: instances: %w", err)
	}
	var instances []string
	for _, n := range names {
		if CheckName(n) == nil {
			instances = append(instances, n)
		}
	}
	return instances, nil
}

// handOver gives admin the instance's role, logins and database, and
// each login's memberships again with admin as their grantor.
func handOver(ctx context.Context, db *pgx.Conn, instance, admin string) error {
	a := ident(admin)
	statements := []string{"GRANT " + ident(instance) + " TO " + a + " WITH ADMIN OPTION"}
	for _, l := range logins {
		login := ident(Login(instance, l))
		statements = append(statements,
			"GRANT "+login+" TO "+a+" WITH ADMIN OPTION",
			"GRANT "+ident(instance)+" TO "+login+" GRANTED BY "+a,
			"GRANT "+ident(Group(l))+" TO "+login+" GRANTED BY "+a)
	}
	exists, err := databaseExists(ctx, db, instance)
	if err != nil {
		return err
	}
	if exists {
		statements = append(statements, "GRANT CONNECT, CREATE ON DATABASE "+ident(instance)+" TO "+a)
	}
	for _, s := range statements {
		if _, err := db.Exec(ctx, s); err != nil {
			return fmt.Errorf("provision: %s: %w", s, err)
		}
	}
	return nil
}

// reassignIn is reassign in the instance's database, when it exists.
func reassignIn(ctx context.Context, db *pgx.Conn, instance, old, admin string,
	connect func(ctx context.Context, database string) (*pgx.Conn, error)) error {
	exists, err := databaseExists(ctx, db, instance)
	if err != nil || !exists {
		return err
	}
	own, err := connect(ctx, instance)
	if err != nil {
		return err
	}
	defer func() { _ = own.Close(context.Background()) }()
	return reassign(ctx, own, old, admin)
}

// reassign moves what old owns in db's database to admin and drops its
// rights there and its memberships' grants.
func reassign(ctx context.Context, db *pgx.Conn, old, admin string) error {
	s := "REASSIGN OWNED BY " + ident(old) + " TO " + ident(admin) + "; DROP OWNED BY " + ident(old)
	if _, err := db.Exec(ctx, s); err != nil {
		return fmt.Errorf("provision: %s: %w", s, err)
	}
	return nil
}

// checkOldAdmin refuses to rotate away from a role that is not the
// platform's administrator: run as the superuser, dropping it would cut
// an instance off its database or break every instance. old must be what
// Platform accepts as an administrator (adminRole) and hold every group
// WITH ADMIN OPTION from a superuser, as Platform grants it. A role that
// is gone passes: the rotation ran before.
func checkOldAdmin(ctx context.Context, db *pgx.Conn, old string) error {
	exists, why, err := adminRole(ctx, db, old)
	if err != nil || !exists {
		return err
	}
	if why == "" {
		why, err = missingGroup(ctx, db, old)
		if err != nil {
			return err
		}
	}
	if why != "" {
		return fmt.Errorf("provision: -rotate-admin %s is not the platform's administrator: %s", old, why)
	}
	return nil
}

// checkNewAdmin refuses an administrator for Platform that -rotate-admin
// would refuse later, so every administrator can be rotated away from.
func checkNewAdmin(ctx context.Context, db *pgx.Conn, admin string) error {
	exists, why, err := adminRole(ctx, db, admin)
	if err != nil {
		return err
	}
	if !exists {
		why = "no such role"
	}
	if why != "" {
		return fmt.Errorf("provision: -admin %s cannot be the platform's administrator: %s", admin, why)
	}
	return nil
}

// adminRole says whether name exists and, when it may not be an
// administrator, why: it must be a login and no superuser, not a group,
// the platform's monitor, or named as an instance or an instance's login.
func adminRole(ctx context.Context, db *pgx.Conn, name string) (bool, string, error) {
	var exists, login, super bool
	err := db.QueryRow(ctx, `SELECT count(*) > 0, coalesce(bool_or(rolcanlogin), false), coalesce(bool_or(rolsuper), false)
FROM pg_roles WHERE rolname = $1`, name).Scan(&exists, &login, &super)
	if err != nil {
		return false, "", fmt.Errorf("provision: role %s: %w", name, err)
	}
	switch {
	case !exists:
		return false, "", nil
	case !login || super:
		return true, "not a login without superuser", nil
	case name == Monitor || CheckName(name) == nil:
		return true, "the platform's monitor or an instance's name", nil
	}
	for _, l := range logins {
		if name == Group(l) || instanceLogin(name, l) {
			return true, "a group or an instance's login", nil
		}
	}
	return true, "", nil
}

// missingGroup names a group old does not hold WITH ADMIN OPTION from a
// superuser, or is empty.
func missingGroup(ctx context.Context, db *pgx.Conn, old string) (string, error) {
	for _, l := range logins {
		var holds bool
		err := db.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_auth_members a
JOIN pg_roles g ON g.oid = a.roleid JOIN pg_roles m ON m.oid = a.member JOIN pg_roles gr ON gr.oid = a.grantor
WHERE g.rolname = $1 AND m.rolname = $2 AND a.admin_option AND gr.rolsuper)`, Group(l), old).Scan(&holds)
		if err != nil {
			return "", fmt.Errorf("provision: %s of %s: %w", Group(l), old, err)
		}
		if !holds {
			return "it does not hold " + Group(l) + " WITH ADMIN OPTION from a superuser", nil
		}
	}
	return "", nil
}
