// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"io/fs"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

// maxExceptionDays is how far ahead a scan exception may expire: it is
// looked at again at least this often.
const maxExceptionDays = 31

type scanException struct {
	Vulnerability string `yaml:"vulnerability"`
	Package       struct {
		Name    string `yaml:"name"`
		Version string `yaml:"version"`
	} `yaml:"package"`
	Image   string `yaml:"image"`
	Scan    string `yaml:"scan"`
	Reason  string `yaml:"reason"`
	Expires string `yaml:"expires"`
}

// A scan exception lets one known vulnerability of one package version in
// one image pass the release scan while no fixed upstream release exists
// (docs/explanation/security.md, Supply chain). Every image names its own
// exception file, empty where it accepts nothing, and no configuration
// grype would find by itself applies to all of them. An entry names the
// vulnerability, the package version, the image and a reason, and it
// expires within a month: an expired one fails here and in the release's
// verify job, which stops the release again.
func TestScanExceptionsAreNarrowAndExpire(t *testing.T) {
	root := openRoot(t)
	for _, shared := range []string{".grype.yaml", ".grype.yml", ".grype"} {
		if _, err := fs.Stat(root.FS(), shared); err == nil {
			t.Errorf("%s would apply to every image; exceptions belong in the image's own file", shared)
		}
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for image, job := range imageJobs(loadRelease(t)) {
		file := job.With["exceptions"]
		raw, err := fs.ReadFile(root.FS(), file)
		if err != nil {
			t.Errorf("%s: exceptions %q: %v", image, file, err)
			continue
		}
		var config struct {
			Ignore []scanException `yaml:"ignore"`
		}
		if err := yaml.Unmarshal(raw, &config); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		for _, e := range config.Ignore {
			checkException(t, file, image, e.Image, e, today)
		}
	}
}

// checkException checks e, an exception of the file of owner (an image or
// a scan), which e names as named.
func checkException(t *testing.T, file, owner, named string, e scanException, today time.Time) {
	t.Helper()
	if e.Vulnerability == "" || e.Package.Name == "" || e.Package.Version == "" || e.Reason == "" {
		t.Errorf("%s: %+v must name the vulnerability, the package, its version and a reason", file, e)
	}
	if named != owner {
		t.Errorf("%s: %s names %q; the file is %s's", file, e.Vulnerability, named, owner)
	}
	expires, err := time.Parse(time.DateOnly, e.Expires)
	switch {
	case err != nil:
		t.Errorf("%s: %s: expires %q is not a date: %v", file, e.Vulnerability, e.Expires, err)
	case !expires.After(today):
		t.Errorf("%s: %s expired on %s: fix it, or review it and set a new date", file, e.Vulnerability, e.Expires)
	case expires.After(today.AddDate(0, 0, maxExceptionDays)):
		t.Errorf("%s: %s expires on %s, more than %d days ahead", file, e.Vulnerability, e.Expires, maxExceptionDays)
	}
}

// The source scans (make vulns) take their exceptions from one file of
// the same kind: each entry names its scan, go with a Go database id,
// web with a GitHub advisory id.
func TestSourceScanExceptionsAreNarrowAndExpire(t *testing.T) {
	const file = "dev/scan-exceptions.yaml"
	raw, err := fs.ReadFile(openRoot(t).FS(), file)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Ignore []scanException `yaml:"ignore"`
	}
	if err := yaml.Unmarshal(raw, &config); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	prefixes := map[string]string{"go": "GO-", "web": "GHSA-"}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for _, e := range config.Ignore {
		prefix, known := prefixes[e.Scan]
		if !known || !strings.HasPrefix(e.Vulnerability, prefix) {
			t.Errorf("%s: %s names scan %q; go takes GO- ids, web GHSA- ids", file, e.Vulnerability, e.Scan)
			continue
		}
		checkException(t, file, e.Scan, e.Scan, e, today)
	}
}
