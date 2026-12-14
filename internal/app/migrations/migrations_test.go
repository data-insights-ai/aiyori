// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package migrations_test

import (
	"fmt"
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/migrations"
)

var fileName = regexp.MustCompile(`^\d{5}_[a-z0-9_]+\.sql$`)

// Expand-only (AGENTS.md): a statement that removes, renames, retypes or
// tightens must declare the release that stopped using what it changes,
// and so must one that removes rows (TRUNCATE, or DELETE as a statement
// of its own; a function's body, indented, deletes only when called).
var contracting = regexp.MustCompile(`(?im)\b(drop\s+(table|column|schema|index|type|function|view|constraint)|rename\s+|` +
	`alter\s+column\s+\S+\s+(type|set\s+not\s+null|drop\s+not\s+null)|truncate)\b|^delete\s+from\b`)

var contractDeclaration = regexp.MustCompile(`(?m)^-- contract: v\d+\.\d+\.\d+ \S`)

// A check that only accepts more (a new enum value) is replaced by
// dropping it and adding the wider one under the same name. The release
// before never writes what only the new check allows, so it runs on the
// new schema: no contraction, if the file declares `-- widens: <name>
// <why>` and adds a CHECK of that name. That the new check is wider is
// for the review to see.
var (
	widensDeclaration = regexp.MustCompile(`(?m)^-- widens: (\S+) \S`)
	dropConstraint    = `(?i)\bdrop\s+constraint\s+(?:if\s+exists\s+)?%s\b`
	addCheck          = `(?i)\badd\s+constraint\s+%s\s+check\b`
)

// An index built concurrently in a file without a transaction is dropped
// first when a failed build (lock_timeout) left it invalid: DROP INDEX
// CONCURRENTLY IF EXISTS of the index, right followed by its CREATE
// [UNIQUE] INDEX CONCURRENTLY under the same name, the DROP naming the
// schema of the table the index is on (so no search_path redirects it).
// When the file introduces the index (no other migration of any set
// creates it), the drop removes only what the file builds and the release
// before runs on the result: no contraction. A drop of an index another
// migration created (the release before runs without it meanwhile, and a
// unique one or an ON CONFLICT target may be what it relies on), an
// unqualified one, one of another index or one not rebuilt right after
// is one.
var rebuild = regexp.MustCompile(`(?is)\bdrop\s+index\s+concurrently\s+if\s+exists\s+(?:(\w+)\.)?(\w+)\s*;\s*` +
	`(create\s+(?:unique\s+)?index\s+concurrently\s+(\w+)\s+on\s+(?:only\s+)?(?:(\w+)\.)?\w+)`)

// created finds the names of the indexes a migration creates.
var created = regexp.MustCompile(`(?i)\bcreate\s+(?:unique\s+)?index\s+(?:concurrently\s+)?(?:if\s+not\s+exists\s+)?(\w+)`)

// createdIndexes are the lower-case names of the indexes sql creates.
func createdIndexes(sql string) []string {
	var names []string
	for _, m := range created.FindAllStringSubmatch(sql, -1) {
		names = append(names, strings.ToLower(m[1]))
	}
	return names
}

// withoutRebuilds is sql without the drops of the indexes it introduces
// and rebuilds, in a file that runs without a transaction; elsewhere
// holds the indexes other migrations create.
func withoutRebuilds(sql string, elsewhere map[string]bool) string {
	if !strings.Contains(sql, "-- +goose NO TRANSACTION") {
		return sql
	}
	return rebuild.ReplaceAllStringFunc(sql, func(m string) string {
		p := rebuild.FindStringSubmatch(m)
		dropSchema, dropped, create, name, tableSchema := p[1], p[2], p[3], p[4], p[5]
		if !strings.EqualFold(dropped, name) || elsewhere[strings.ToLower(name)] ||
			dropSchema == "" || !strings.EqualFold(dropSchema, tableSchema) {
			return m
		}
		return create
	})
}

// withoutWidenings is sql without the drops of the checks it declares to
// widen and replaces with a check of the same name.
func withoutWidenings(sql string) string {
	for _, m := range widensDeclaration.FindAllStringSubmatch(sql, -1) {
		name := regexp.QuoteMeta(m[1])
		if regexp.MustCompile(fmt.Sprintf(addCheck, name)).MatchString(sql) {
			sql = regexp.MustCompile(fmt.Sprintf(dropConstraint, name)).ReplaceAllString(sql, "")
		}
	}
	return sql
}

func TestMigrationsAreNamedAndExpandOnly(t *testing.T) {
	creators := indexCreators(t)
	for _, set := range migrations.Sets() {
		if set.Vendor {
			continue
		}
		entries, err := fs.ReadDir(set.Dir, ".")
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) == 0 {
			t.Errorf("%s: no migrations", set.Table)
		}
		versions := map[string]string{}
		for _, entry := range entries {
			checkMigration(t, set, entry.Name(), createdElsewhere(creators, set.Table+"/"+entry.Name()))
			// Two branches may pick the same number; goose refuses the set then.
			version, _, _ := strings.Cut(entry.Name(), "_")
			if other, taken := versions[version]; taken {
				t.Errorf("%s: %s and %s share version %s", set.Table, other, entry.Name(), version)
			}
			versions[version] = entry.Name()
		}
		// goose refuses a missing version too, so each takes the next number.
		for n := 1; n <= len(entries); n++ {
			if _, ok := versions[fmt.Sprintf("%05d", n)]; !ok {
				t.Errorf("%s: version %05d is missing", set.Table, n)
			}
		}
	}
}

// indexCreators are the migrations of every set that create each index,
// by its lower-case name. Sets share one database, and an index's name
// is looked at without its schema, so no migration rebuilds an index
// another set created either.
func indexCreators(t *testing.T) map[string]map[string]bool {
	t.Helper()
	creators := map[string]map[string]bool{}
	for _, set := range migrations.Sets() {
		if set.Dir == nil { // a vendor's set, applied by its own code
			continue
		}
		entries, err := fs.ReadDir(set.Dir, ".")
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			content, err := fs.ReadFile(set.Dir, entry.Name())
			if err != nil {
				t.Fatal(err)
			}
			for _, index := range createdIndexes(string(content)) {
				if creators[index] == nil {
					creators[index] = map[string]bool{}
				}
				creators[index][set.Table+"/"+entry.Name()] = true
			}
		}
	}
	return creators
}

// createdElsewhere are the indexes a migration other than file creates.
func createdElsewhere(creators map[string]map[string]bool, file string) map[string]bool {
	elsewhere := map[string]bool{}
	for index, files := range creators {
		if len(files) > 1 || !files[file] {
			elsewhere[index] = true
		}
	}
	return elsewhere
}

// checkMigration checks the migration name of set; elsewhere holds the
// indexes other migrations create.
func checkMigration(t *testing.T, set migrations.Set, name string, elsewhere map[string]bool) {
	t.Helper()
	if !fileName.MatchString(name) {
		t.Errorf("%s: %s is not named NNNNN_what.sql", set.Table, name)
		return
	}
	content, err := fs.ReadFile(set.Dir, name)
	if err != nil {
		t.Fatal(err)
	}
	sql := string(content)
	if !strings.Contains(sql, "-- +goose Up") {
		t.Errorf("%s: no goose Up section", name)
	}
	if strings.Contains(sql, "-- +goose Down") {
		t.Errorf("%s: has a Down section; rollbacks keep the schema (expand-only)", name)
	}
	if contracting.MatchString(withoutRebuilds(withoutWidenings(sql), elsewhere)) && !contractDeclaration.MatchString(sql) {
		t.Errorf("%s contracts the schema without a '-- contract: vX.Y.Z <why>' line", name)
	}
}

// A change that an older release cannot read through is a contraction,
// relaxing NOT NULL included: old code scans the column into a non-pointer.
func TestContractionsAreRecognised(t *testing.T) {
	for sql, want := range map[string]bool{
		"ALTER TABLE t ALTER COLUMN email DROP NOT NULL;": true,
		"ALTER TABLE t ALTER COLUMN email SET NOT NULL;":  true,
		"ALTER TABLE t ALTER COLUMN n TYPE bigint;":       true,
		"ALTER TABLE t DROP COLUMN legacy;":               true,
		"ALTER TABLE t RENAME TO u;":                      true,
		"ALTER TABLE t ADD COLUMN kind text DEFAULT 'x';": false,
		"CREATE INDEX i ON t (c);":                        false,
		"DELETE FROM integrations.shares;":                true,
		"TRUNCATE chat.attachments;":                      true,
		"BEGIN\n    DELETE FROM t WHERE id = old.id;":     false,
	} {
		if got := contracting.MatchString(sql); got != want {
			t.Errorf("%q: contracting = %v, want %v", sql, got, want)
		}
	}
}

func TestOnlyADeclaredWideningIsNoContraction(t *testing.T) {
	const replace = "ALTER TABLE chat.messages DROP CONSTRAINT system_kind,\n" +
		"    ADD CONSTRAINT system_kind CHECK (kind IN ('added', 'owner')) NOT VALID;"
	for sql, want := range map[string]bool{
		"-- widens: system_kind takes owner\n" + replace: false,
		replace: true,
		"-- widens: other_check takes owner\n" + replace:                                      true,
		"-- widens: system_kind takes owner\nALTER TABLE t DROP CONSTRAINT system_kind;":      true,
		"-- widens: system_kind takes owner\n" + replace + "\nALTER TABLE t DROP COLUMN old;": true,
	} {
		if got := contracting.MatchString(withoutWidenings(sql)); got != want {
			t.Errorf("%q: contracting = %v, want %v", sql, got, want)
		}
	}
}

func TestVendorMigrationsRunInTheirSchema(t *testing.T) {
	for _, set := range migrations.Sets() {
		if set.Vendor && set.Schema == "" {
			t.Errorf("%s names no schema; its objects would land wherever the search path points", set.Table)
		}
	}
}

// Rebuilding an index the file introduces (drop, then create under its
// name in the table's schema, concurrently, without a transaction) is no
// contraction; any other drop of an index is, a rebuild of one another
// migration created and an unqualified drop included.
func TestOnlyARebuiltIndexIsNoContraction(t *testing.T) {
	const noTx = "-- +goose NO TRANSACTION\n-- +goose Up\nSET lock_timeout = '5s';\n"
	elsewhere := map[string]bool{"kept_unique": true}
	for sql, want := range map[string]bool{
		noTx + "DROP INDEX CONCURRENTLY IF EXISTS identity.invites_due;\nCREATE INDEX CONCURRENTLY invites_due ON identity.invites (created_at);": false,
		noTx + "DROP INDEX CONCURRENTLY IF EXISTS s.i;\nCREATE UNIQUE INDEX CONCURRENTLY i ON s.t (c);":                                           false,
		noTx + "DROP INDEX CONCURRENTLY IF EXISTS s.old;\nCREATE INDEX CONCURRENTLY new ON s.t (c);":                                              true,
		noTx + "DROP INDEX CONCURRENTLY IF EXISTS s.i;":                                                                                           true,
		noTx + "DROP INDEX CONCURRENTLY IF EXISTS s.i;\nALTER TABLE s.t ADD COLUMN c int;\nCREATE INDEX CONCURRENTLY i ON s.t (c);":               true,
		noTx + "DROP INDEX s.i;\nCREATE INDEX CONCURRENTLY i ON s.t (c);":                                                                         true,
		"-- +goose Up\nDROP INDEX CONCURRENTLY IF EXISTS s.i;\nCREATE INDEX CONCURRENTLY i ON s.t (c);":                                           true,
		noTx + "DROP INDEX CONCURRENTLY IF EXISTS s.i;\nCREATE INDEX CONCURRENTLY i ON s.t (c);\nDROP INDEX s.other;":                             true,
		// Another migration created it (unique): the release before runs without it meanwhile.
		noTx + "DROP INDEX CONCURRENTLY IF EXISTS s.kept_unique;\nCREATE INDEX CONCURRENTLY kept_unique ON s.t (c);": true,
		noTx + "DROP INDEX CONCURRENTLY IF EXISTS other.i;\nCREATE INDEX CONCURRENTLY i ON s.t (c);":                 true,
		// Unqualified: the search_path decides which index goes.
		noTx + "DROP INDEX CONCURRENTLY IF EXISTS i;\nCREATE INDEX CONCURRENTLY i ON t (c);":   true,
		noTx + "DROP INDEX CONCURRENTLY IF EXISTS i;\nCREATE INDEX CONCURRENTLY i ON s.t (c);": true,
	} {
		if got := contracting.MatchString(withoutRebuilds(sql, elsewhere)); got != want {
			t.Errorf("%q: contracting = %v, want %v", sql, got, want)
		}
	}
}

// An index another set's migration created counts as created elsewhere
// too: sets share one database. The file that creates it alone does not.
func TestAnIndexOfAnotherSetIsCreatedElsewhere(t *testing.T) {
	creators := map[string]map[string]bool{
		"shared": {"chat_migrations/00001_a.sql": true},
		"mine":   {"identity_migrations/00032_b.sql": true},
		"twice":  {"identity_migrations/00032_b.sql": true, "chat_migrations/00002_c.sql": true},
	}
	got := createdElsewhere(creators, "identity_migrations/00032_b.sql")
	if !got["shared"] || got["mine"] || !got["twice"] {
		t.Errorf("created elsewhere %v, want shared and twice", got)
	}
	const rebuild = "-- +goose NO TRANSACTION\n-- +goose Up\nDROP INDEX CONCURRENTLY IF EXISTS s.shared;\nCREATE INDEX CONCURRENTLY shared ON s.t (c);"
	if !contracting.MatchString(withoutRebuilds(rebuild, got)) {
		t.Error("a rebuild of another set's index is no contraction")
	}
}
