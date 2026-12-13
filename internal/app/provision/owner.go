// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package provision

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// errNotOwn refuses a role or database of the instance's name that is not
// the instance's own: provisioning never takes over what another instance
// or the platform made.
var errNotOwn = errors.New("provision: not the instance's own")

// role is what the cluster says of a role.
type roleState struct {
	exists     bool
	login      bool
	privileged bool     // superuser, CREATEROLE, CREATEDB, replication or BYPASSRLS
	memberOf   []string // the roles it is a member of
	members    []string // the roles that are members of it
}

// checkOwn refuses to provision the instance over roles or a database of
// its names that are not its own, before anything changes. The instance's
// role cannot log in, is a member of nothing, and only the instance's
// logins and the administrator (who created it) are its members; each
// login can log in, holds no privilege, is a member only of its group and
// the instance's role, and has no member but the administrator; the
// database belongs to the instance's migrate login.
func checkOwn(ctx context.Context, db *pgx.Conn, instance string) error {
	var admin string
	if err := db.QueryRow(ctx, "SELECT current_user").Scan(&admin); err != nil {
		return fmt.Errorf("provision: current user: %w", err)
	}
	return checkOwnAs(ctx, db, instance, []string{admin})
}

// checkOwnAs is checkOwn with admins as the administrators that may be
// members: the old and the new one while RotateAdmin hands over.
func checkOwnAs(ctx context.Context, db *pgx.Conn, instance string, admins []string) error {
	all := logins
	own := slices.Clone(admins)
	for _, l := range all {
		own = append(own, Login(instance, l))
	}
	r, err := readRole(ctx, db, instance)
	if err != nil {
		return err
	}
	if r.exists && (r.login || r.privileged || len(r.memberOf) > 0 || !subset(r.members, own)) {
		return fmt.Errorf("%w: role %s (login %v, privileged %v, member of %v, members %v)", errNotOwn, instance,
			r.login, r.privileged, r.memberOf, r.members)
	}
	for _, l := range all {
		if err := checkLogin(ctx, db, instance, l, admins); err != nil {
			return err
		}
	}
	var owner string
	err = db.QueryRow(ctx, "SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = $1", instance).Scan(&owner)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("provision: database %s: %w", instance, err)
	}
	if err == nil && owner != Login(instance, "migrate") {
		return fmt.Errorf("%w: database %s belongs to %s", errNotOwn, instance, owner)
	}
	return nil
}

// checkLogin refuses the instance's login l when it exists and is not
// the instance's own.
func checkLogin(ctx context.Context, db *pgx.Conn, instance, l string, admins []string) error {
	login := Login(instance, l)
	r, err := readRole(ctx, db, login)
	if err != nil || !r.exists {
		return err
	}
	groups := []string{instance, Group(l)}
	if !r.login || r.privileged || !subset(r.memberOf, groups) || !subset(r.members, admins) {
		return fmt.Errorf("%w: login %s (login %v, privileged %v, member of %v, members %v)", errNotOwn, login,
			r.login, r.privileged, r.memberOf, r.members)
	}
	return nil
}

func readRole(ctx context.Context, db *pgx.Conn, role string) (roleState, error) {
	r := roleState{exists: true}
	err := db.QueryRow(ctx, `SELECT rolcanlogin, rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls
FROM pg_roles WHERE rolname = $1`, role).Scan(&r.login, &r.privileged)
	if errors.Is(err, pgx.ErrNoRows) {
		return roleState{}, nil
	}
	if err != nil {
		return roleState{}, fmt.Errorf("provision: role %s: %w", role, err)
	}
	const memberships = `SELECT g.rolname, m.rolname FROM pg_auth_members a
JOIN pg_roles g ON g.oid = a.roleid JOIN pg_roles m ON m.oid = a.member WHERE g.rolname = $1 OR m.rolname = $1`
	rows, err := db.Query(ctx, memberships, role)
	if err != nil {
		return roleState{}, fmt.Errorf("provision: memberships of %s: %w", role, err)
	}
	defer rows.Close()
	for rows.Next() {
		var group, member string
		if err := rows.Scan(&group, &member); err != nil {
			return roleState{}, fmt.Errorf("provision: memberships of %s: %w", role, err)
		}
		if group == role {
			r.members = append(r.members, member)
		} else {
			r.memberOf = append(r.memberOf, group)
		}
	}
	if err := rows.Err(); err != nil {
		return roleState{}, fmt.Errorf("provision: memberships of %s: %w", role, err)
	}
	return r, nil
}

func subset(have, allowed []string) bool {
	for _, h := range have {
		if !slices.Contains(allowed, h) {
			return false
		}
	}
	return true
}

// errSingleInstance refuses a cluster whose groups are a single-instance
// install's logins (init.sql makes aiyori_migrate and its kin logins of
// the same names): granting them to the administrator and to instance
// logins would hand that install's database to every instance.
var errSingleInstance = errors.New("provision: the cluster already serves a single-instance install; " +
	"many instances on one platform need a PostgreSQL cluster of their own (deploy/OPERATIONS.md, Many instances on one platform)")

// checkGroups refuses, before anything changes, a group that exists and
// is not the platform's (checkGroup). A password shows only to a
// superuser (pg_authid), so only Platform checks it.
func checkGroups(ctx context.Context, db *pgx.Conn, admin string) error {
	var current string
	var authid bool
	err := db.QueryRow(ctx, "SELECT current_user, has_table_privilege('pg_catalog.pg_authid', 'SELECT')").Scan(&current, &authid)
	if err != nil {
		return fmt.Errorf("provision: current user: %w", err)
	}
	for _, l := range logins {
		if err := checkGroup(ctx, db, l, []string{admin, current}, authid); err != nil {
			return err
		}
	}
	return nil
}

// checkGroup refuses the group of l when it exists and can log in, holds
// a privilege, is a member of a role, has a member it may not have
// (checkGroupMembers), depends on an object outside the platform's
// databases (checkGroupObjects) or, when authid says the password can be
// read, has a password.
func checkGroup(ctx context.Context, db *pgx.Conn, l string, admins []string, authid bool) error {
	g := Group(l)
	r, err := readRole(ctx, db, g)
	if err != nil || !r.exists {
		return err
	}
	if r.login || r.privileged || len(r.memberOf) > 0 {
		return fmt.Errorf("%w: %s (login %v, privileged %v, member of %v)", errSingleInstance, g, r.login, r.privileged, r.memberOf)
	}
	if err := checkGroupMembers(ctx, db, l, admins); err != nil {
		return err
	}
	if err := checkGroupObjects(ctx, db, g); err != nil {
		return err
	}
	if !authid {
		return nil
	}
	var password bool
	if err := db.QueryRow(ctx, "SELECT rolpassword IS NOT NULL FROM pg_authid WHERE rolname = $1", g).Scan(&password); err != nil {
		return fmt.Errorf("provision: password of %s: %w", g, err)
	}
	if password {
		return fmt.Errorf("%w: %s has a password", errSingleInstance, g)
	}
	return nil
}

// checkGroupMembers refuses a member of the group of l other than the
// administrators, the group's instance logins, and an administrator of
// the platform's: a member holding the group WITH ADMIN OPTION from a
// superuser, which only Platform (or the operator) grants, so the
// administrator can be rotated (deploy/OPERATIONS.md).
func checkGroupMembers(ctx context.Context, db *pgx.Conn, l string, admins []string) error {
	g := Group(l)
	rows, err := db.Query(ctx, `SELECT m.rolname, a.admin_option AND gr.rolsuper FROM pg_auth_members a
JOIN pg_roles m ON m.oid = a.member JOIN pg_roles gr ON gr.oid = a.grantor
WHERE a.roleid = (SELECT oid FROM pg_roles WHERE rolname = $1)`, g)
	if err != nil {
		return fmt.Errorf("provision: members of %s: %w", g, err)
	}
	defer rows.Close()
	for rows.Next() {
		var member string
		var platformAdmin bool
		if err := rows.Scan(&member, &platformAdmin); err != nil {
			return fmt.Errorf("provision: members of %s: %w", g, err)
		}
		if !platformAdmin && !slices.Contains(admins, member) && !instanceLogin(member, l) {
			return fmt.Errorf("%w: %s has the member %s", errSingleInstance, g, member)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("provision: members of %s: %w", g, err)
	}
	return nil
}

// checkGroupObjects refuses a group that owns or holds a right on
// anything (pg_shdepend, readable without superuser) outside Template and
// the instances' databases: a database named as an instance and owned by
// its migrate login. A shared object's row has no database (dbid 0); a
// database's own row (its owner, its CONNECT grants) names it by objid.
func checkGroupObjects(ctx context.Context, db *pgx.Conn, g string) error {
	rows, err := db.Query(ctx, `SELECT coalesce(d.datname::text, ''), coalesce(pg_get_userbyid(d.datdba)::text, ''), s.classid::regclass::text
FROM pg_shdepend s LEFT JOIN pg_database d ON d.oid = CASE WHEN s.dbid <> 0 THEN s.dbid
    WHEN s.classid = 'pg_catalog.pg_database'::regclass THEN s.objid END
WHERE s.refclassid = 'pg_catalog.pg_authid'::regclass AND s.refobjid = (SELECT oid FROM pg_roles WHERE rolname = $1)`, g)
	if err != nil {
		return fmt.Errorf("provision: objects of %s: %w", g, err)
	}
	defer rows.Close()
	for rows.Next() {
		var database, owner, class string
		if err := rows.Scan(&database, &owner, &class); err != nil {
			return fmt.Errorf("provision: objects of %s: %w", g, err)
		}
		instance := CheckName(database) == nil && owner == Login(database, "migrate")
		if database != Template && !instance {
			return fmt.Errorf("%w: %s has an object or right of %s in database %q", errSingleInstance, g, class, database)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("provision: objects of %s: %w", g, err)
	}
	return nil
}

// instanceLogin reports whether member is an instance's login of the
// group of l: <instance>_<l> with an instance name.
func instanceLogin(member, l string) bool {
	instance, ok := strings.CutSuffix(member, "_"+l)
	return ok && CheckName(instance) == nil
}
