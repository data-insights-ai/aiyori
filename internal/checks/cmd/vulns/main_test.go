// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var today = time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)

const exceptions = `ignore:
  - vulnerability: GO-2026-0001
    package: { name: example.org/a, version: v1.0.0 }
    scan: go
    reason: no fix upstream yet
    expires: 2026-12-31
  - vulnerability: GO-2026-0002
    package: { name: example.org/a, version: v1.0.0 }
    scan: go
    reason: expired
    expires: 2026-12-08
  - vulnerability: GHSA-aaaa-bbbb-cccc
    package: { name: some-package, version: 1.2.3 }
    scan: web
    reason: no fix upstream yet
    expires: 2026-12-31
`

// config opens govulncheck's stream.
const config = `{"config": {"scanner_name": "govulncheck"}}` + "\n"

// finding is one govulncheck finding of example.org/a@v1.0.0; called
// says whether the trace reaches the vulnerable function.
func finding(id, fixed string, called bool) string {
	function := ""
	if called {
		function = "Parse"
	}
	return `{"finding": {"osv": "` + id + `", "fixed_version": "` + fixed + `", "trace": [` +
		`{"module": "example.org/a", "version": "v1.0.0", "package": "example.org/a", "function": "` + function + `"}]}}` + "\n"
}

func file(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "exceptions.yaml")
	if err := os.WriteFile(path, []byte(exceptions), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A called vulnerability with a fix stops the scan unless an exception
// that has not expired names it; one only imported, or without a fix,
// does not.
func TestACalledFixedVulnerabilityStopsTheGoScan(t *testing.T) {
	stream := config +
		finding("GO-2026-0001", "v1.0.1", true) + // excepted
		finding("GO-2026-0002", "v1.0.1", true) + // its exception expired
		finding("GO-2026-0002", "v1.0.1", true) + // the same again
		finding("GO-2026-0003", "v1.0.1", false) + // not called
		finding("GO-2026-0004", "", true) // no fix
	var out strings.Builder
	err := run([]string{"go", file(t)}, strings.NewReader(stream), &out, today)
	if err == nil || out.String() != "GO-2026-0002 example.org/a@v1.0.0 (fixed in v1.0.1)\n" {
		t.Errorf("%q, %v", out.String(), err)
	}
	out.Reset()
	err = run([]string{"go", file(t)}, strings.NewReader(config+finding("GO-2026-0001", "v1.0.1", true)), &out, today)
	if err != nil || out.Len() != 0 {
		t.Errorf("an excepted finding: %q, %v", out.String(), err)
	}
}

// advisory is one advisory of pnpm audit's report on some-package@1.2.3.
func advisory(id, severity, patched string) string {
	return `"` + id + `": {"github_advisory_id": "` + id + `", "module_name": "some-package", "severity": "` + severity +
		`", "patched_versions": "` + patched + `", "findings": [{"version": "1.2.3", "paths": ["a>some-package"]}]}`
}

// An advisory of severity high or above with a patched version stops the
// scan unless an exception names it; a lower one, or one without a patch,
// does not.
func TestAHighFixedAdvisoryStopsTheWebScan(t *testing.T) {
	report := `{"advisories": {` + strings.Join([]string{
		advisory("GHSA-aaaa-bbbb-cccc", "critical", ">=1.2.4"), // excepted
		advisory("GHSA-dddd-eeee-ffff", "high", ">=1.2.4"),
		advisory("GHSA-gggg-hhhh-iiii", "moderate", ">=1.2.4"),
		advisory("GHSA-jjjj-kkkk-llll", "critical", "<0.0.0"),
	}, ", ") + `}, "metadata": {"vulnerabilities": {}}}`
	var out strings.Builder
	err := run([]string{"web", file(t)}, strings.NewReader(report), &out, today)
	if err == nil || out.String() != "GHSA-dddd-eeee-ffff some-package@1.2.3 (patched >=1.2.4)\n" {
		t.Errorf("%q, %v", out.String(), err)
	}
	out.Reset()
	err = run([]string{"web", file(t)}, strings.NewReader(`{"advisories": {}, "metadata": {}}`), &out, today)
	if err != nil || out.Len() != 0 {
		t.Errorf("a clean report: %q, %v", out.String(), err)
	}
}

// A severity is compared without case; a low one passes.
func TestALowAdvisoryPassesInAnyCase(t *testing.T) {
	report := `{"advisories": {` + advisory("GHSA-gggg-hhhh-iiii", "Moderate", ">=1.2.4") + `}, "metadata": {}}`
	var out strings.Builder
	err := run([]string{"web", file(t)}, strings.NewReader(report), &out, today)
	if err != nil || out.Len() != 0 {
		t.Errorf("%q, %v", out.String(), err)
	}
	out.Reset()
	report = `{"advisories": {` + advisory("GHSA-dddd-eeee-ffff", "HIGH", ">=1.2.4") + `}, "metadata": {}}`
	if err := run([]string{"web", file(t)}, strings.NewReader(report), &out, today); err == nil {
		t.Error("a HIGH advisory passed")
	}
}

// Whatever this command cannot read for sure stops the scan rather than
// pass: no report, a report without its parts, a severity it does not
// know, a summary its advisories do not match, a finding without a module.
func TestWhatIsNotUnderstoodStopsTheScan(t *testing.T) {
	for _, c := range []struct{ name, scan, output string }{
		{"no output", "go", ""},
		{"text", "go", "No vulnerabilities found."},
		{"a finding without a trace", "go", config + `{"finding": {"osv": "GO-2026-0005", "fixed_version": "v1.0.1", "trace": []}}`},
		{"a frame without a module", "go", config + `{"finding": {"osv": "GO-2026-0005", "fixed_version": "v1.0.1", "trace": [{"function": "Parse"}]}}`},
		{"an error", "web", `{"error": {"code": "ERR_PNPM_AUDIT_BAD_RESPONSE"}}`},
		{"no advisories", "web", `{"metadata": {}}`},
		{"null metadata", "web", `{"advisories": {}, "metadata": null}`},
		{"no severity", "web", `{"advisories": {` + advisory("GHSA-aaaa-aaaa-aaaa", "", ">=1.2.4") + `}, "metadata": {}}`},
		{"an unknown severity", "web", `{"advisories": {` + advisory("GHSA-aaaa-aaaa-aaaa", "severe", ">=1.2.4") + `}, "metadata": {}}`},
		{"a count without advisories", "web", `{"advisories": {}, "metadata": {"vulnerabilities": {"high": 1, "critical": 0}}}`},
	} {
		var out strings.Builder
		if err := run([]string{c.scan, file(t)}, strings.NewReader(c.output), &out, today); err == nil {
			t.Errorf("%s: %s passed", c.scan, c.name)
		}
	}
}
