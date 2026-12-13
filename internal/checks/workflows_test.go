// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

var (
	imageLine   = regexp.MustCompile(`^\s*image:\s*(\S+)`)
	pinnedImage = regexp.MustCompile(`@sha256:[0-9a-f]{64}$`)
)

// Every container image a workflow runs is pinned by its digest, so a
// moved tag runs nothing new (supply chain; Dependabot updates it). The
// actions' pins are pinact's (make actions-lint).
func TestWorkflowsPinTheirImages(t *testing.T) {
	root := openRoot(t)
	files, err := fs.Glob(root.FS(), ".github/workflows/*.yml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no workflows: %v", err)
	}
	for _, file := range files {
		raw, err := fs.ReadFile(root.FS(), file)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if m := imageLine.FindStringSubmatch(line); m != nil && !strings.Contains(m[1], "${{") && !pinnedImage.MatchString(m[1]) {
				t.Errorf("%s:%d: image not pinned by digest: %s", file, i+1, m[1])
			}
		}
	}
}

// The images the release builds start from base images pinned by digest,
// so a moved tag builds nothing new.
func TestReleasedImagesStartFromPinnedImages(t *testing.T) {
	root := openRoot(t)
	for _, file := range []string{"deploy/Dockerfile", "deploy/web/Dockerfile", "deploy/postgres/Dockerfile"} {
		raw, err := fs.ReadFile(root.FS(), file)
		if err != nil {
			t.Fatal(err)
		}
		froms := 0
		for line := range strings.Lines(string(raw)) {
			fields := strings.Fields(line)
			if len(fields) < 2 || !strings.EqualFold(fields[0], "FROM") {
				continue
			}
			// --platform=$BUILDPLATFORM: a stage that cross-compiles.
			if strings.HasPrefix(fields[1], "--platform=") {
				fields = fields[1:]
			}
			froms++
			if image := fields[1]; image != "scratch" && !pinnedImage.MatchString(image) && !isStage(string(raw), image) {
				t.Errorf("%s: FROM %s is not pinned by digest", file, image)
			}
		}
		if froms == 0 {
			t.Errorf("%s has no FROM", file)
		}
	}
}

// isStage reports whether name is an earlier stage of the Dockerfile.
func isStage(dockerfile, name string) bool {
	for line := range strings.Lines(dockerfile) {
		fields := strings.Fields(line)
		if len(fields) >= 4 && strings.EqualFold(fields[0], "FROM") && strings.EqualFold(fields[2], "AS") && fields[3] == name {
			return true
		}
	}
	return false
}
