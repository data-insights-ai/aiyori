// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package composefile_test

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/deploy/compose/composefile"
)

// A service's environment is interpolated as Compose does.
func TestEnvInterpolatesAsCompose(t *testing.T) {
	s := composefile.Service{Environment: map[string]any{
		"DEFAULTED": "${UNSET:-fallback}", "EMPTY_DEFAULTED": "${EMPTY:-fallback}", "EMPTY_KEPT": "${EMPTY-fallback}",
		"SET": "https://${HOST:-localhost}:${PORT:-8443}", "BARE": "${UNSET}", "NUMBER": 3, "NONE": nil,
	}}
	host := map[string]string{"EMPTY": "", "HOST": "chat.example.org"}
	got := s.Env(func(name string) (string, bool) { v, ok := host[name]; return v, ok })
	want := map[string]string{
		"DEFAULTED": "fallback", "EMPTY_DEFAULTED": "fallback", "EMPTY_KEPT": "",
		"SET": "https://chat.example.org:8443", "BARE": "", "NUMBER": "3", "NONE": "",
	}
	if !maps.Equal(got, want) {
		t.Errorf("env %v, want %v", got, want)
	}
}

func TestLoadReadsTheComposeFile(t *testing.T) {
	f, err := composefile.Load("../compose.yaml")
	if err != nil || f.Services["work"].Environment["DATABASE_URL"] == nil || !f.Networks["db"].Internal {
		t.Errorf("compose.yaml: %v", err)
	}
	if _, err := composefile.Load("missing.yaml"); err == nil {
		t.Error("a missing file loaded")
	}
}

// A DSN breaks the database rule unless it verifies the CA, names a
// client certificate exactly when the workload's is unset, and has no
// password.
func TestDatabaseURLProblems(t *testing.T) {
	workload := map[string]string{"TLS_CERT": "c", "TLS_KEY": "k", "TLS_CA_CERT": "a"}
	for _, c := range []struct {
		env  map[string]string
		want int
	}{
		{map[string]string{}, 0},
		{map[string]string{"DATABASE_URL": "sslmode=verify-full sslrootcert=ca sslcert=c sslkey=k"}, 0},
		{map[string]string{"DATABASE_URL": "sslmode=require"}, 3},
		{map[string]string{"DATABASE_URL": "sslmode=verify-full sslrootcert=ca password=x"}, 2},
		{map[string]string{"DATABASE_URL": "sslmode=verify-full sslrootcert=ca", "TLS_CERT": "c"}, 2},
	} {
		if got := composefile.DatabaseURLProblems(c.env); len(got) != c.want {
			t.Errorf("%v: %v, want %d problems", c.env, got, c.want)
		}
	}
	workload["DATABASE_URL"] = "sslmode=verify-full sslrootcert=ca"
	if got := composefile.DatabaseURLProblems(workload); len(got) != 0 {
		t.Errorf("workload certificate: %v", got)
	}
}

// Load lays later files over earlier ones as Compose does: anchors and
// merge keys resolve within each file first, mappings merge, sequences
// append, scalars replace and !reset empties an entry.
func TestLoadMergesFilesAsCompose(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base.yaml")
	over := filepath.Join(dir, "over.yaml")
	write := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(base, `x-hardened: &hardened
  read_only: true
  cap_drop: [ALL]
  mem_limit: 64m
services:
  web:
    <<: *hardened
    mem_limit: 128m
    ports: ["8443:8443/tcp"]
    tmpfs: [/tmp]
    networks: {public: {}}
    labels: {a: "1"}
    environment: {A: a, B: b}
`)
	write(over, `services:
  web:
    read_only: false
    ports: !reset []
    tmpfs: [/run]
    networks: {proxy: {}}
    labels: {b: "2"}
    environment: {B: c}
networks:
  proxy: {name: "${NET}", external: true}
`)
	f, err := composefile.Load(base, over)
	if err != nil {
		t.Fatal(err)
	}
	web := f.Services["web"]
	switch {
	case web.ReadOnly, web.MemLimit != "128m", !slices.Equal(web.CapDrop, []string{"ALL"}):
		t.Errorf("scalars and merge keys: %+v", web)
	case len(web.Ports) != 0, !slices.Equal(web.Tmpfs, []string{"/tmp", "/run"}):
		t.Errorf("sequences: ports %v, tmpfs %v", web.Ports, web.Tmpfs)
	case !maps.Equal(web.Labels, map[string]string{"a": "1", "b": "2"}), web.Environment["A"] != "a", web.Environment["B"] != "c":
		t.Errorf("mappings: labels %v, environment %v", web.Labels, web.Environment)
	case len(web.Networks.Content) != 4:
		t.Errorf("networks: %d nodes, want public and proxy", len(web.Networks.Content))
	case !f.Networks["proxy"].External || f.Networks["proxy"].Name != "${NET}":
		t.Errorf("network proxy: %+v", f.Networks["proxy"])
	}
}
