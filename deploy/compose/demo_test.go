// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/deploy/compose/composefile"
)

func loadDemo(t *testing.T) composefile.File {
	t.Helper()
	f, err := composefile.Load("demo.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// Demo mode is off unless demo.yaml is added: compose.yaml names no
// demo setting.
func TestTheStackRunsNoDemo(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "DEMO_") || strings.Contains(string(data), "scripted") {
		t.Error("compose.yaml names a demo setting; demo mode belongs in demo.yaml")
	}
}

// demo.yaml only adds: the api and the work role get the demo settings,
// web the internal network demo, and its own service is hardened, sits on
// db and demo alone and writes only the attachments.
func TestTheDemoOverlayOnlyAdds(t *testing.T) {
	t.Parallel()
	f := loadDemo(t)
	want := map[string][]string{
		"api":  {"AI_PROVIDER", "DEMO_LANGUAGE", "DEMO_MAX_VISITORS", "DEMO_MODE", "DEMO_VISITS_PER_ADDRESS", "DEMO_VISIT_LENGTH"},
		"work": {"AI_FAKE_DELAY", "AI_PROVIDER", "DEMO_AI_LIMIT", "DEMO_LANGUAGE", "DEMO_MODE"},
	}
	for name, keys := range want {
		s := f.Services[name]
		if got := slices.Sorted(maps.Keys(s.Environment)); !slices.Equal(got, keys) {
			t.Errorf("%s: demo.yaml sets %v, want %v", name, got, keys)
		}
		if s.Image != "" || s.User != "" || len(s.Volumes) > 0 || len(s.Secrets) > 0 || len(s.Ports) > 0 || networkNames(t, s.Networks) != nil {
			t.Errorf("%s: demo.yaml changes more than its settings", name)
		}
	}
	if web := f.Services["web"]; !slices.Equal(networkNames(t, web.Networks), []string{"demo"}) || len(web.Environment) > 0 || len(web.Volumes) > 0 {
		t.Errorf("web: demo.yaml changes more than the demo network")
	}
	if got := slices.Sorted(maps.Keys(f.Services)); !slices.Equal(got, []string{"api", "demo", "web", "work"}) {
		t.Errorf("demo.yaml touches %v", got)
	}
	if n, ok := f.Networks["demo"]; !ok || !n.Internal || len(f.Networks) != 1 {
		t.Errorf("networks %+v: demo.yaml adds only the internal network demo", f.Networks)
	}
}

func TestTheDemoServiceIsHardened(t *testing.T) {
	t.Parallel()
	s := loadDemo(t).Services["demo"]
	checkHardened(t, "demo", s)
	if got := networkNames(t, s.Networks); !slices.Equal(got, []string{"db", "demo"}) {
		t.Errorf("networks %v, want [db demo]", got)
	}
	var writable []string
	for _, v := range s.Volumes {
		if !strings.HasSuffix(v, ":ro") {
			source, _, _ := strings.Cut(v, ":")
			writable = append(writable, source)
		}
	}
	if !slices.Equal(writable, []string{"attachments"}) || len(s.Ports) > 0 || len(s.Secrets) > 0 {
		t.Errorf("writable %v, ports %v, secrets %v", writable, s.Ports, s.Secrets)
	}
	dsn, _ := s.Environment["DATABASE_URL"].(string)
	for _, part := range []string{"user=aiyori_migrate", "sslmode=verify-full", "sslcert=", "sslkey="} {
		if !strings.Contains(dsn, part) {
			t.Errorf("DATABASE_URL lacks %s", part)
		}
	}
	if s.Environment["DEMO_MODE"] != "true" {
		t.Error("the demo service runs without DEMO_MODE=true")
	}
}
