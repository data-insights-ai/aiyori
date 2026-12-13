// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"io/fs"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

// The versions Dependabot cannot see are listed in dev/pins.yaml with the
// files that hold them, so an update changes every copy and nothing is
// forgotten. The list must match the files on every run; only the
// release's verify job sets PIN_REVIEW_DAYS, so an entry not reviewed for
// that long stops a release, not a pull request.
func TestPinsAreListedAndReviewed(t *testing.T) {
	root := openRoot(t)
	raw, err := fs.ReadFile(root.FS(), "dev/pins.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Pins []struct {
			Pin      string   `yaml:"pin"`
			Files    []string `yaml:"files"`
			Reviewed string   `yaml:"reviewed"`
		} `yaml:"pins"`
	}
	if err := yaml.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	maxDays, _ := strconv.Atoi(os.Getenv("PIN_REVIEW_DAYS"))
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for _, p := range list.Pins {
		if p.Pin == "" || len(p.Files) == 0 {
			t.Errorf("dev/pins.yaml: %+v must name the pin and its files", p)
		}
		for _, file := range p.Files {
			content, err := fs.ReadFile(root.FS(), file)
			if err != nil || !strings.Contains(string(content), p.Pin) {
				t.Errorf("dev/pins.yaml: %s does not hold %s (%v)", file, p.Pin, err)
			}
		}
		reviewed, err := time.Parse(time.DateOnly, p.Reviewed)
		switch {
		case err != nil:
			t.Errorf("dev/pins.yaml: %s: reviewed %q is not a date: %v", p.Pin, p.Reviewed, err)
		case maxDays > 0 && today.Sub(reviewed) > time.Duration(maxDays)*24*time.Hour:
			t.Errorf("dev/pins.yaml: %s was last reviewed on %s: check its upstream, then set reviewed to today", p.Pin, p.Reviewed)
		}
	}
}
