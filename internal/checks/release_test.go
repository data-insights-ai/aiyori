// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const (
	releaseWorkflow = ".github/workflows/release.yml"
	imageWorkflow   = ".github/workflows/release-image.yml"
)

type workflow struct {
	On struct {
		Push struct {
			Tags []string `yaml:"tags"`
		} `yaml:"push"`
	} `yaml:"on"`
	Permissions map[string]string      `yaml:"permissions"`
	Jobs        map[string]workflowJob `yaml:"jobs"`
}

type workflowJob struct {
	Needs       []string          `yaml:"needs"`
	Permissions map[string]string `yaml:"permissions"`
	Uses        string            `yaml:"uses"`
	With        map[string]string `yaml:"with"`
	Steps       []workflowStep    `yaml:"steps"`
}

type workflowStep struct {
	Uses string            `yaml:"uses"`
	With map[string]string `yaml:"with"`
	Run  string            `yaml:"run"`
}

func loadWorkflow(t *testing.T, file string) workflow {
	t.Helper()
	raw, err := fs.ReadFile(openRoot(t).FS(), file)
	if err != nil {
		t.Fatal(err)
	}
	var w workflow
	if err := yaml.Unmarshal(raw, &w); err != nil {
		t.Fatal(err)
	}
	return w
}

func loadRelease(t *testing.T) workflow { return loadWorkflow(t, releaseWorkflow) }

// imageJobs are the release's jobs that build an image (release-image.yml),
// by the image they build.
func imageJobs(w workflow) map[string]workflowJob {
	jobs := map[string]workflowJob{}
	for _, job := range w.Jobs {
		if job.Uses == "./"+imageWorkflow {
			jobs[job.With["name"]] = job
		}
	}
	return jobs
}

func runs(job workflowJob) string {
	var run strings.Builder
	for _, step := range job.Steps {
		run.WriteString(step.Run)
	}
	return run.String()
}

// The release workflow runs only for a version tag and reads by default.
// It builds the three images for both architectures, each after the tag
// is checked to be on main, and pushes them by digest alone; publish signs
// them and their SBOMs and tags them only after that (deploy/OPERATIONS.md,
// Deploy a release). The release's text is its section of CHANGELOG.md.
func TestReleaseBuildsSignsAndDescribesTheImages(t *testing.T) {
	w := loadRelease(t)
	if len(w.On.Push.Tags) != 1 || !strings.HasPrefix(w.On.Push.Tags[0], "v") {
		t.Errorf("triggers on tags %v, want one version pattern", w.On.Push.Tags)
	}
	if len(w.Permissions) != 1 || w.Permissions["contents"] != "read" {
		t.Errorf("default permissions %v, want contents: read only", w.Permissions)
	}
	if !strings.Contains(runs(w.Jobs["verify"]), "merge-base --is-ancestor") {
		t.Error("verify does not check that the tag is on main")
	}
	images := imageJobs(w)
	want := map[string][2]string{
		"aiyori":          {"deploy/Dockerfile", "."},
		"aiyori-web":      {"deploy/web/Dockerfile", "."},
		"aiyori-postgres": {"deploy/postgres/Dockerfile", "deploy/postgres"},
	}
	for image, built := range want {
		job, ok := images[image]
		if !ok || [2]string{job.With["file"], job.With["context"]} != built {
			t.Errorf("%s is built from %v, want %v", image, [2]string{job.With["file"], job.With["context"]}, built)
		}
		if !slices.Contains(job.Needs, "verify") {
			t.Errorf("%s needs %v; it pushes only after verify", image, job.Needs)
		}
		if !slices.Contains(w.Jobs["publish"].Needs, image) {
			t.Errorf("publish does not wait for %s", image)
		}
	}
	checkImageWorkflow(t, loadWorkflow(t, imageWorkflow).Jobs["image"])
	commands := runs(w.Jobs["publish"])
	for _, want := range []string{
		`cosign sign --yes --recursive "$API"`, `cosign sign --yes --recursive "$WEB"`, `cosign sign --yes --recursive "$POSTGRES"`, `for arch in amd64 arm64; do`,
		`--predicate "images/aiyori-postgres/aiyori-postgres-$arch.spdx.json" "$POSTGRES"`, "cosign attest --yes --type spdxjson",
		"imagetools create --tag", "--notes-file build/release-notes.md",
	} {
		if !strings.Contains(commands, want) {
			t.Errorf("publish does not run %q", want)
		}
	}
	if strings.Index(commands, "imagetools create") < strings.Index(commands, "cosign attest") {
		t.Error("publish tags the images before it signs them")
	}
}

// checkImageWorkflow: each image is pushed by digest alone for both
// architectures, and each platform described and scanned with the gate
// and the image's own exceptions.
func checkImageWorkflow(t *testing.T, job workflowJob) {
	t.Helper()
	built := false
	for _, step := range job.Steps {
		if strings.HasPrefix(step.Uses, "docker/build-push-action@") {
			built = step.With["platforms"] == "linux/amd64,linux/arm64" && step.With["push"] == "" && step.With["tags"] == "" &&
				strings.Contains(step.With["outputs"], "push-by-digest=true")
		}
	}
	if !built {
		t.Error("the images are not built for linux/amd64 and linux/arm64 and pushed by digest alone")
	}
	commands := runs(job)
	for _, want := range []string{
		`.platform.architecture == $arch`, `for arch in amd64 arm64; do`,
		`"registry:$REGISTRY/$IMAGE@$AMD64"`, `"registry:$REGISTRY/$IMAGE@$ARM64"`,
		`"sbom:$IMAGE-$arch.spdx.json" --config "$EXCEPTIONS" --fail-on high --only-fixed`,
	} {
		if !strings.Contains(commands, want) {
			t.Errorf("the image job does not run %q", want)
		}
	}
}

// A release builds from its tag alone: no job restores a cache another run
// wrote, of Go, npm or Docker layers, so nothing but the tag reaches a
// signed image.
func TestReleaseBuildsWithoutACache(t *testing.T) {
	root := openRoot(t)
	for _, file := range []string{releaseWorkflow, imageWorkflow} {
		raw, err := fs.ReadFile(root.FS(), file)
		if err != nil {
			t.Fatal(err)
		}
		for _, cached := range []string{"actions/cache", "restore-keys", "cache-from", "cache-to"} {
			if strings.Contains(string(raw), cached) {
				t.Errorf("%s uses %s", file, cached)
			}
		}
		for name, job := range loadWorkflow(t, file).Jobs {
			checkSetupCachesNothing(t, file+": job "+name, job)
		}
	}
}

func checkSetupCachesNothing(t *testing.T, job string, j workflowJob) {
	t.Helper()
	for _, step := range j.Steps {
		if strings.HasPrefix(step.Uses, "actions/setup-go@") && step.With["cache"] != "false" {
			t.Errorf("%s: setup-go caches; want cache: false", job)
		}
		if strings.HasPrefix(step.Uses, "actions/setup-node@") && step.With["package-manager-cache"] != "false" {
			t.Errorf("%s: setup-node caches; want package-manager-cache: false", job)
		}
	}
}

// Publish takes each image job's files by the job's exact name into a
// folder of their own and accepts only one sha256 digest per image, none
// twice, before a digest reaches the environment or images.env.
func TestPublishTakesEachImageByItsName(t *testing.T) {
	publish := loadRelease(t).Jobs["publish"]
	got := map[string]string{}
	for _, step := range publish.Steps {
		if !strings.HasPrefix(step.Uses, "actions/download-artifact@") {
			continue
		}
		if step.With["pattern"] != "" || step.With["merge-multiple"] != "" {
			t.Errorf("publish downloads %q by pattern; name each artifact", step.With["pattern"])
		}
		got[step.With["name"]] = step.With["path"]
	}
	for image := range imageJobs(loadRelease(t)) {
		if path := got["image-"+image]; path != "images/"+image {
			t.Errorf("publish downloads image-%s into %q, want images/%s", image, path, image)
		}
	}
	commands := runs(publish)
	for _, want := range []string{`=~ ^sha256:[0-9a-f]{64}$ ]]`, `has the digest of`} {
		if !strings.Contains(commands, want) {
			t.Errorf("publish does not check the digests (%q)", want)
		}
	}
	if strings.Index(commands, "has the digest of") > strings.Index(commands, "GITHUB_ENV") {
		t.Error("publish writes a digest before it checks it")
	}
}

// Only the publish job may sign, and no job that runs the Go or npm
// toolchain (and with it every dependency's code) holds a write
// permission.
func TestReleaseKeepsWritesAwayFromTheToolchains(t *testing.T) {
	jobs := loadRelease(t).Jobs
	for name, job := range loadWorkflow(t, imageWorkflow).Jobs {
		jobs["release-image "+name] = job
	}
	for _, name := range slices.Sorted(maps.Keys(jobs)) {
		job := jobs[name]
		if (job.Permissions["id-token"] == "write") != (name == "publish") {
			t.Errorf("job %s: id-token %q; only publish signs", name, job.Permissions["id-token"])
		}
		if !runsToolchain(job) {
			continue
		}
		for scope, level := range job.Permissions {
			if level == "write" {
				t.Errorf("job %s runs make or pnpm with %s: write", name, scope)
			}
		}
	}
}

func runsToolchain(job workflowJob) bool {
	for _, step := range job.Steps {
		if strings.Contains(step.Run, "make ") || strings.Contains(step.Run, "pnpm") || strings.Contains(step.Run, "go ") ||
			strings.HasPrefix(step.Uses, "actions/setup-go@") || strings.HasPrefix(step.Uses, "actions/setup-node@") {
			return true
		}
	}
	return false
}
