// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package migrations_test

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Squawk checks that a migration keeps its locks short (make
// migrations-lint, .squawk.toml). What it does not know stays here:
//
//   - a column added to a table that exists comes without CHECK, which
//     scans the table under ACCESS EXCLUSIVE; the check follows as a
//     constraint NOT VALID;
//   - a file without a transaction (-- +goose NO TRANSACTION) sets
//     lock_timeout without LOCAL, which outside a transaction does nothing;
//   - SET NOT NULL follows the VALIDATE of a CHECK (c IS NOT NULL) that an
//     earlier migration added, so no scan runs. Squawk takes any validated
//     constraint whose name holds the column's.
//
// A table the same file creates is empty and unseen, so none of this
// applies to it. The files Squawk's excluded_paths name ran on hosts
// before the checks and are never changed; they still teach the checks
// after them.
var (
	comment       = regexp.MustCompile(`--[^\n]*`)
	dollarQuoted  = regexp.MustCompile(`(?s)\$([a-z_]*)\$.*?\$([a-z_]*)\$`)
	space         = regexp.MustCompile(`\s+`)
	createTable   = regexp.MustCompile(`^create (?:unlogged )?table (?:if not exists )?([^\s(]+)`)
	alterTable    = regexp.MustCompile(`^alter table (?:if exists )?(?:only )?([^\s(]+) (.*)$`)
	addColumn     = regexp.MustCompile(`^add (?:column )?(?:if not exists )?(\S+) .*\bcheck\b`)
	addNotNull    = regexp.MustCompile(`^add constraint (\S+) check \((\S+) is not null\)`)
	validate      = regexp.MustCompile(`^validate constraint (\S+)`)
	setNotNull    = regexp.MustCompile(`^alter (?:column )?(\S+) set not null\b`)
	localTimeout  = regexp.MustCompile(`^set local lock_timeout\b`)
	noTransaction = regexp.MustCompile(`(?m)^-- \+goose NO TRANSACTION\s*$`)
	excludedPath  = regexp.MustCompile(`"([^"]+\.sql)"`)
)

// grandfathered is the SHA-256 of .squawk.toml's excluded_paths, sorted,
// one per line: the list is frozen, and a new migration passes the checks.
const grandfathered = "af26289b4ccacbd52e20036cebd6244f66540110d0fa950a3e24e05e83a1e4fb"

func TestMigrationsKeepWhatSquawkDoesNotCheck(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	config, err := os.ReadFile(filepath.Join(root, ".squawk.toml"))
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, m := range excludedPath.FindAllStringSubmatch(string(config), -1) {
		paths = append(paths, m[1])
	}
	slices.Sort(paths)
	if sum := sha256.Sum256([]byte(strings.Join(paths, "\n") + "\n")); hex.EncodeToString(sum[:]) != grandfathered {
		t.Error(".squawk.toml: excluded_paths changed; it lists only the migrations hosts ran before the check")
	}
	checks := map[string]notNullChecks{}
	err = filepath.WalkDir(filepath.Join(root, "internal"), func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(file, ".sql") || !strings.Contains(filepath.ToSlash(file), "/migrations/") {
			return err
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		sql, err := os.ReadFile(file) // #nosec G304 -- a migration of this repository
		if err != nil {
			return err
		}
		dir := path.Dir(rel)
		if checks[dir].added == nil {
			checks[dir] = newNotNullChecks()
		}
		for _, problem := range lockProblems(string(sql), checks[dir]) {
			if !slices.Contains(paths, rel) {
				t.Errorf("%s: %s", rel, problem)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLockProblems(t *testing.T) {
	const (
		added   = "ALTER TABLE s.t ADD CONSTRAINT t_c_set CHECK (c IS NOT NULL) NOT VALID;"
		notNull = "ALTER TABLE s.t VALIDATE CONSTRAINT t_c_set;\nALTER TABLE s.t ALTER c SET NOT NULL;"
	)
	for name, c := range map[string]struct {
		earlier, sql string
		want         int
	}{
		"check on a new column":       {"", "ALTER TABLE s.t ADD COLUMN c text CHECK (c <> '');", 1},
		"check as a constraint":       {"", "ALTER TABLE s.t ADD COLUMN c text, ADD CONSTRAINT k CHECK (c <> '') NOT VALID;", 0},
		"check of a table it creates": {"", "CREATE TABLE s.n (id uuid);\nALTER TABLE s.n ADD COLUMN c text CHECK (c <> '');", 0},
		"check in a function body":    {"", "DO $$ BEGIN ALTER TABLE s.t ADD COLUMN c text CHECK (c <> ''); END $$;", 0},
		"local without a transaction": {"", "-- +goose NO TRANSACTION\nSET LOCAL lock_timeout = '5s';", 1},
		"without a transaction":       {"", "-- +goose NO TRANSACTION\nSET lock_timeout = '5s';", 0},
		"not null without a check":    {"", notNull, 1},
		"not null on another check":   {"ALTER TABLE s.t ADD CONSTRAINT t_c_set CHECK (c <> '') NOT VALID;", notNull, 1},
		"not null before validating":  {added, "ALTER TABLE s.t ALTER c SET NOT NULL;\nALTER TABLE s.t VALIDATE CONSTRAINT t_c_set;", 1},
		"not null after validating":   {added, notNull, 0},
	} {
		checks := newNotNullChecks()
		lockProblems(c.earlier, checks)
		if got := lockProblems(c.sql, checks); len(got) != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// notNullChecks are what the migrations of a folder before the one checked
// added, the CHECK (c IS NOT NULL) constraints by name as "table.column",
// and the columns a validated one proves.
type notNullChecks struct {
	added  map[string]string
	proven map[string]bool
}

func newNotNullChecks() notNullChecks {
	return notNullChecks{added: map[string]string{}, proven: map[string]bool{}}
}

// lockProblems are what the migration sql does that Squawk lets pass; it
// adds to checks the NOT NULL checks sql adds, for the migrations after it.
func lockProblems(sql string, checks notNullChecks) []string {
	created := map[string]bool{}
	adds := map[string]string{}
	var problems []string
	for _, s := range statementsOf(sql) {
		if m := createTable.FindStringSubmatch(s); m != nil {
			created[m[1]] = true
		}
		if localTimeout.MatchString(s) && noTransaction.MatchString(sql) {
			problems = append(problems, "sets lock_timeout LOCAL in a file without a transaction")
		}
		m := alterTable.FindStringSubmatch(s)
		if m == nil || created[m[1]] {
			continue
		}
		for _, action := range actionsOf(m[2]) {
			problems = append(problems, actionProblems(m[1], action, checks, adds)...)
		}
	}
	maps.Copy(checks.added, adds)
	return problems
}

// actionProblems are those of one action of an ALTER TABLE of table.
func actionProblems(table, action string, checks notNullChecks, adds map[string]string) []string {
	if a := addNotNull.FindStringSubmatch(action); a != nil {
		adds[a[1]] = table + "." + a[2]
	}
	if v := validate.FindStringSubmatch(action); v != nil && checks.added[v[1]] != "" {
		checks.proven[checks.added[v[1]]] = true
	}
	if c := setNotNull.FindStringSubmatch(action); c != nil && !checks.proven[table+"."+c[1]] {
		return []string{"column " + c[1] + " of " + table + " is set NOT NULL without a validated CHECK (" + c[1] + " IS NOT NULL) an earlier migration added"}
	}
	if c := addColumn.FindStringSubmatch(action); c != nil && !strings.HasPrefix(action, "add constraint ") {
		return []string{"column " + c[1] + " of " + table + " comes with CHECK; add it as a constraint NOT VALID"}
	}
	return nil
}

// actionsOf splits an ALTER TABLE's actions at the commas outside
// parentheses.
func actionsOf(actions string) []string {
	var out []string
	depth, start := 0, 0
	for i, r := range actions {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(actions[start:i]))
				start = i + 1
			}
		}
	}
	return append(out, strings.TrimSpace(actions[start:]))
}

// statementsOf are sql's statements, lower case, one space between words,
// without comments and without the bodies of functions and DO blocks,
// whose statements run only when called.
func statementsOf(sql string) []string {
	sql = dollarQuoted.ReplaceAllString(comment.ReplaceAllString(strings.ToLower(sql), ""), "$$$$")
	sql = strings.ReplaceAll(sql, `"`, "")
	var out []string
	for s := range strings.SplitSeq(sql, ";") {
		if s = strings.TrimSpace(space.ReplaceAllString(s, " ")); s != "" {
			out = append(out, s)
		}
	}
	return out
}
