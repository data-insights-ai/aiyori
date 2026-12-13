// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package migrations_test

import (
	"context"
	"errors"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
)

var updateRights = flag.Bool("update-rights", false, "rewrite rights.txt and rights-work.txt from the migrated database")

// TestEachLoginHoldsOnlyItsListedRights compares every right the api's
// login (aiyori_app), the work role's (aiyori_work) and audit-prune's
// (aiyori_audit_retention) hold after all migrations with their lists. A
// migration that grants
// something new fails here until the file is rewritten with
// -update-rights and its diff reviewed (AGENTS.md, migrations).
func TestEachLoginHoldsOnlyItsListedRights(t *testing.T) {
	conn := migrated(t)
	for login, file := range map[string]string{
		"aiyori_app": "rights.txt", "aiyori_work": "rights-work.txt", "aiyori_audit_retention": "rights-audit-retention.txt",
	} {
		core, modules := splitRights(rights(t, conn, login))
		compareRights(t, login, file, core, os.DirFS("."), ".")
		for _, m := range features.List() {
			if m.Schema != nil {
				// A module's list lives beside its migrations (module.Schema.Rights).
				compareRights(t, login, file, modules[m.Name], m.Schema.Rights, filepath.Join("..", "..", "modules", m.Name, "internal", "postgres"))
			}
		}
	}
}

// splitRights parts a login's rights into the core's and each module's,
// by the schema they are in.
func splitRights(all string) (string, map[string]string) {
	schemas := map[string]bool{}
	for _, m := range features.List() {
		schemas[m.Name] = m.Schema != nil
	}
	var core strings.Builder
	modules := map[string]string{}
	for line := range strings.Lines(all) {
		_, object, _ := strings.Cut(line, " ")
		schema, _, _ := strings.Cut(object, ".")
		schema, _, _ = strings.Cut(schema, ":")
		if schemas[schema] {
			modules[schema] += line
		} else {
			core.WriteString(line)
		}
	}
	return core.String(), modules
}

// compareRights compares what a login holds with the list file in fsys,
// rewriting it in dir with -update-rights; a list that is missing is empty.
func compareRights(t *testing.T, login, file, got string, fsys fs.FS, dir string) {
	t.Helper()
	if *updateRights && (got != "" || dir == ".") {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := fs.ReadFile(fsys, file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s's rights differ from %s in %s (run with -update-rights and review the diff):\n%s", login, file, dir, rightsDiff(string(want), got))
	}
}

// rightsDiff is the lines only one of two lists holds: "+" for a right
// the login holds beyond the list, "-" for one listed it does not hold.
func rightsDiff(want, got string) string {
	listed, held := strings.Split(want, "\n"), strings.Split(got, "\n")
	var out strings.Builder
	for _, line := range held {
		if line != "" && !slices.Contains(listed, line) {
			out.WriteString("+ " + line + "\n")
		}
	}
	for _, line := range listed {
		if line != "" && !slices.Contains(held, line) {
			out.WriteString("- " + line + "\n")
		}
	}
	return out.String()
}

// The work role reads no secret of a person: no session, passkey,
// invitation or sign-on provider (its client secret) or link, of an API
// key only what limits it (to rebuild its asker), not its hash, and no
// address or WebAuthn handle (it reads identity.accounts).
func TestTheWorkLoginReadsNoSecretOfAPerson(t *testing.T) {
	conn := migrated(t)
	for _, table := range []string{
		"identity.sessions", "identity.passkeys",
		"identity.invites", "identity.sign_on_providers", "identity.sign_on_links",
	} {
		var may bool
		const reads = "SELECT has_table_privilege('aiyori_work', $1, 'SELECT')" +
			" OR has_any_column_privilege('aiyori_work', $1, 'SELECT')"
		err := conn.QueryRow(t.Context(), reads, table).Scan(&may)
		if err != nil {
			t.Fatal(err)
		}
		if may {
			t.Errorf("aiyori_work may read %s", table)
		}
	}
	for _, column := range [][2]string{{"identity.users", "email"}, {"identity.users", "webauthn_handle"}, {"identity.api_keys", "secret_hash"}} {
		var may bool
		const reads = "SELECT has_column_privilege('aiyori_work', $1, $2, 'SELECT')"
		if err := conn.QueryRow(t.Context(), reads, column[0], column[1]).Scan(&may); err != nil {
			t.Fatal(err)
		}
		if may {
			t.Errorf("aiyori_work may read %s.%s", column[0], column[1])
		}
	}
}

// migrated is a superuser connection to a migrated test database.
func migrated(t *testing.T) *pgx.Conn {
	t.Helper()
	_, name := testdb.New(t)
	conn, err := pgx.Connect(t.Context(), testdb.Server()+" dbname="+name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

// rightsQuery lists what the login can do, granted to it or to PUBLIC: the
// has_*_privilege functions answer both, so a right an extension or a
// default gives everyone shows up too. Objects count in the schemas the
// login may use, where it can reach them; columns list grants of their own.
const rightsQuery = `
WITH usable AS (
    SELECT n.oid, n.nspname FROM pg_namespace n
    WHERE n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
      AND has_schema_privilege($1, n.oid, 'USAGE')
)
SELECT 'database: ' || string_agg(p, ', ' ORDER BY p)
FROM unnest(ARRAY['CONNECT', 'CREATE', 'TEMPORARY']) p
WHERE has_database_privilege($1, current_database(), p)
UNION ALL
SELECT 'schema ' || n.nspname || ': ' || string_agg(p, ', ' ORDER BY p)
FROM pg_namespace n, unnest(ARRAY['USAGE', 'CREATE']) p
WHERE n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
  AND has_schema_privilege($1, n.nspname, p)
GROUP BY n.nspname
UNION ALL
SELECT 'table ' || u.nspname || '.' || c.relname || ': ' || string_agg(p, ', ' ORDER BY p)
FROM pg_class c JOIN usable u ON u.oid = c.relnamespace,
     unnest(ARRAY['SELECT', 'INSERT', 'UPDATE', 'DELETE', 'TRUNCATE', 'REFERENCES', 'TRIGGER']) p
WHERE c.relkind IN ('r', 'p', 'v', 'm', 'f') AND has_table_privilege($1, c.oid, p)
GROUP BY u.nspname, c.relname
UNION ALL
SELECT 'columns ' || table_schema || '.' || table_name || ': ' || privilege_type || ' (' || string_agg(column_name, ', ' ORDER BY column_name) || ')'
FROM information_schema.column_privileges c
WHERE grantee = $1
  AND NOT EXISTS (SELECT FROM information_schema.role_table_grants t
                  WHERE t.grantee = c.grantee AND t.table_schema = c.table_schema
                    AND t.table_name = c.table_name AND t.privilege_type = c.privilege_type)
GROUP BY table_schema, table_name, privilege_type
UNION ALL
SELECT 'sequence ' || u.nspname || '.' || c.relname || ': ' || string_agg(p, ', ' ORDER BY p)
FROM pg_class c JOIN usable u ON u.oid = c.relnamespace, unnest(ARRAY['USAGE', 'SELECT', 'UPDATE']) p
WHERE c.relkind = 'S' AND has_sequence_privilege($1, c.oid, p)
GROUP BY u.nspname, c.relname
UNION ALL
SELECT 'function ' || u.nspname || '.' || f.proname || '(' || pg_get_function_identity_arguments(f.oid) || '): EXECUTE'
FROM pg_proc f JOIN usable u ON u.oid = f.pronamespace
WHERE has_function_privilege($1, f.oid, 'EXECUTE')
ORDER BY 1`

func rights(t *testing.T, conn *pgx.Conn, login string) string {
	t.Helper()
	rows, err := conn.Query(t.Context(), rightsQuery, login)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n") + "\n"
}

// The work login cannot name who asked a run: the api checks the work
// role's audit entries against the run's tool grant (audit.Runs), which
// only the api writes; the runs table, which the work role writes, is no
// such record.
func TestTheWorkLoginCannotNameWhoAskedARun(t *testing.T) {
	conn := migrated(t)
	var may bool
	const writes = "SELECT has_table_privilege('aiyori_work', 'assistant.run_tool_grants', 'INSERT, UPDATE, DELETE, TRUNCATE')" +
		" OR has_any_column_privilege('aiyori_work', 'assistant.run_tool_grants', 'INSERT, UPDATE')"
	if err := conn.QueryRow(t.Context(), writes).Scan(&may); err != nil {
		t.Fatal(err)
	}
	if may {
		t.Error("aiyori_work may write assistant.run_tool_grants")
	}
	// A woken run names who asked only for a task the person set through
	// the API (person_set), which the api copies into the grant.
	const sets = "SELECT has_table_privilege('aiyori_work', 'assistant.tasks', 'INSERT, UPDATE')" +
		" OR has_column_privilege('aiyori_work', 'assistant.tasks', 'person_set', 'INSERT, UPDATE')"
	if err := conn.QueryRow(t.Context(), sets).Scan(&may); err != nil {
		t.Fatal(err)
	}
	if may {
		t.Error("aiyori_work may set assistant.tasks.person_set")
	}
}
