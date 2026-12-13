// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package provision

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// drop drops the instance's database, as the administrator. DROP DATABASE
// … WITH (FORCE) would also have to end the autovacuum workers in it, which
// only a superuser or pg_signal_backend may (PostgreSQL 18's
// pg_signal_autovacuum_worker does not count there), and pg_signal_backend
// would let the administrator end any session on the cluster. So it
// closes the database to new connections, ends the sessions of the
// instance's own logins (the administrator holds their rights, roles),
// and drops it without FORCE, which ends autovacuum workers itself. A
// session of any other role makes the drop fail, and the database opens
// again.
func drop(ctx context.Context, db *pgx.Conn, instance string) error {
	exists, err := databaseExists(ctx, db, instance)
	if err != nil || !exists {
		return err
	}
	d := ident(instance)
	if _, err := db.Exec(ctx, "ALTER DATABASE "+d+" ALLOW_CONNECTIONS false"); err != nil {
		return fmt.Errorf("provision: close %s: %w", instance, err)
	}
	err = endSessions(ctx, db, instance)
	if err == nil {
		_, err = db.Exec(ctx, "DROP DATABASE "+d)
	}
	if err != nil {
		_, reopen := db.Exec(context.Background(), "ALTER DATABASE "+d+" ALLOW_CONNECTIONS true")
		return errors.Join(fmt.Errorf("provision: drop %s: %w", instance, err), reopen)
	}
	return nil
}

// endSessions ends the sessions of the instance's logins in its database
// and waits for each to end.
func endSessions(ctx context.Context, db *pgx.Conn, instance string) error {
	own := make([]string, 0, len(logins))
	for _, l := range logins {
		own = append(own, Login(instance, l))
	}
	var left int
	err := db.QueryRow(ctx, `SELECT count(*) FILTER (WHERE NOT pg_terminate_backend(pid, 5000)) FROM pg_stat_activity
WHERE datname = $1 AND usename = ANY($2) AND pid <> pg_backend_pid()`, instance, own).Scan(&left)
	if err != nil {
		return fmt.Errorf("end the sessions: %w", err)
	}
	if left > 0 {
		return fmt.Errorf("%d sessions of its logins did not end", left)
	}
	return nil
}
