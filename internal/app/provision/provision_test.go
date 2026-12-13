// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package provision

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// Each login on a shared cluster gets the settings init.sql gives the
// Compose host's login of its group, so both deployments bound the same
// statements and transactions.
func TestLoginsGetInitSQLsSettings(t *testing.T) {
	initSQL, err := os.ReadFile("../../../deploy/compose/postgres/init.sql")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{}
	for _, m := range regexp.MustCompile(`(?m)^ALTER ROLE aiyori_(\w+) SET (\w+ = '[^']+');$`).FindAllStringSubmatch(string(initSQL), -1) {
		want[m[1]] = append(want[m[1]], m[2])
	}
	if len(want) == 0 {
		t.Fatal("init.sql sets no login's settings")
	}
	// The exporter's login is the platform's on a shared cluster.
	delete(want, "monitor")
	for login, w := range want {
		got := slices.Sorted(slices.Values(settings[login]))
		if !slices.Equal(got, slices.Sorted(slices.Values(w))) {
			t.Errorf("%s: %v, init.sql %v", login, got, w)
		}
	}
	for login := range settings {
		if _, ok := want[login]; !ok {
			t.Errorf("%s has settings init.sql does not give it", login)
		}
	}
}

// An instance's name has no underscore, so no instance's role is another's login.
func TestInstanceNamesAreIdentifiersOfTheirOwn(t *testing.T) {
	for _, ok := range []string{"acme", "acmegmbh", "a1"} {
		if err := CheckName(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "Acme", "1acme", "acme-gmbh", "acme_app", "aiyori", "aiyorix", "postgres", "platform", "monitoring", "template1", "pg_x",
		"a2345678901234567890123456789012", `acme"; DROP`} {
		if CheckName(bad) == nil {
			t.Errorf("%q passes", bad)
		}
	}
}

// A platform's group has, besides its administrator, only instance logins
// of its own workload as members; a single-instance install's login or
// another workload's is not one.
func TestOnlyInstanceLoginsOfItsGroupAreAGroupsMembers(t *testing.T) {
	for _, ok := range [][2]string{{"acme_app", "app"}, {"acme_audit_retention", "audit_retention"}, {"a1_migrate", "migrate"}} {
		if !instanceLogin(ok[0], ok[1]) {
			t.Errorf("%s of %s refused", ok[0], ok[1])
		}
	}
	for _, bad := range [][2]string{{"aiyori_app", "app"}, {"acme_work", "app"}, {"acme_x_app", "app"}, {"_app", "app"}, {"acme", "app"},
		{"postgres_migrate", "migrate"}, {"acme_audit_retention", "retention"}} {
		if instanceLogin(bad[0], bad[1]) {
			t.Errorf("%s of %s passes", bad[0], bad[1])
		}
	}
}
