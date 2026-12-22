// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changelog

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The files each ecosystem of .github/dependabot.yml writes in one of its
// directories, where they exist; github-actions writes the workflows.
var ecosystemFiles = map[string][]string{
	"gomod":          {"go.mod", "go.sum"},
	"npm":            {"package.json", "pnpm-lock.yaml", "package-lock.json"},
	"docker":         {"Dockerfile"},
	"docker-compose": {"compose.yaml"},
}

// ecosystemLocks are the files of ecosystemFiles only a package manager
// writes, whose lines the sign-off check does not read.
var ecosystemLocks = map[string]bool{"go.sum": true, "pnpm-lock.yaml": true, "package-lock.json": true}

// Dependabot's commits pass the sign-off check only in the files a
// configured directory's updates write, so dependencyFiles holds every
// one of them, and nothing else; a directory added there without its
// files here would fail each of its updates as unsigned. Of those, only
// the lock files go unread (lockFile); the others pass by their changed
// lines (versionOnly).
func TestDependencyFilesAreDependabotsFiles(t *testing.T) {
	updated := map[string]bool{}
	for _, u := range dependabotUpdates(t) {
		for _, file := range u.files(t) {
			updated[file] = true
			if !dependencyFile(file) {
				t.Errorf("%s: %s is missing from dependencyFiles", u.Ecosystem, file)
			}
			if lockFile(file) != ecosystemLocks[path.Base(file)] {
				t.Errorf("%s: %s is read as a lock file %v, want %v", u.Ecosystem, file, lockFile(file), !lockFile(file))
			}
		}
	}
	for file := range dependencyFiles {
		if !updated[file] {
			t.Errorf("dependencyFiles holds %s, which no directory of dependabot.yml updates", file)
		}
	}
}

type dependabotUpdate struct {
	Ecosystem   string   `yaml:"package-ecosystem"`
	Directory   string   `yaml:"directory"`
	Directories []string `yaml:"directories"`
}

func dependabotUpdates(t *testing.T) []dependabotUpdate {
	t.Helper()
	raw, err := os.ReadFile("../../.github/dependabot.yml")
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Updates []dependabotUpdate `yaml:"updates"`
	}
	err = yaml.Unmarshal(raw, &config)
	if err != nil || len(config.Updates) == 0 {
		t.Fatalf("dependabot.yml: %d updates, %v", len(config.Updates), err)
	}
	return config.Updates
}

// files are the files the update writes, relative to the repository.
func (u dependabotUpdate) files(t *testing.T) []string {
	t.Helper()
	if u.Ecosystem == "github-actions" {
		return []string{".github/workflows/ci.yml"}
	}
	names, known := ecosystemFiles[u.Ecosystem]
	if !known {
		t.Errorf("%s: an ecosystem this test does not know the files of", u.Ecosystem)
	}
	var files []string
	for _, dir := range append(u.Directories, u.Directory) {
		if dir == "" {
			continue
		}
		before := len(files)
		if u.Ecosystem == "docker" {
			files = append(files, manifests(t, dir[1:])...)
		}
		for _, name := range names {
			file := path.Join(dir[1:], name)
			_, err := os.Stat("../../" + file)
			if err == nil {
				files = append(files, file)
			}
		}
		if len(files) == before {
			t.Errorf("%s %s: none of %v exists", u.Ecosystem, dir, names)
		}
	}
	return files
}

// manifests are the Kubernetes manifests in dir that name an image of
// others, by its digest; ours are named without a version.
func manifests(t *testing.T, dir string) []string {
	t.Helper()
	paths, err := filepath.Glob("../../" + dir + "/*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if imageOfOthers.Match(raw) {
			files = append(files, path.Join(dir, filepath.Base(p)))
		}
	}
	return files
}

var imageOfOthers = regexp.MustCompile(`(?m)^\s*image: \S+@sha256:`)
