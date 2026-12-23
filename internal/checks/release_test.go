// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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
	Name string            `yaml:"name"`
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

// The release workflow runs for a release vX.Y.Z and a pre-release
// vX.Y.Z-beta.N or vX.Y.Z-rc.N and for no other tag, as GitHub matches its
// tag filters; verify refuses a number the filters cannot (rc.0, beta.01)
// before anything is built. A pre-release's notes come from its tag, and its
// GitHub release is a pre-release that is never "latest".
func TestReleaseRunsForAReleaseOrAPreRelease(t *testing.T) {
	w := loadRelease(t)
	matches := func(tag string) bool {
		return slices.ContainsFunc(w.On.Push.Tags, func(p string) bool { return githubFilter(p).MatchString(tag) })
	}
	for _, tag := range []string{"v0.4.7", "v0.5.0", "v10.20.30", "v0.5.0-beta.1", "v0.5.0-beta.3", "v0.5.0-rc.1", "v0.5.0-rc.12"} {
		if !matches(tag) {
			t.Errorf("%s does not run the release", tag)
		}
	}
	for _, tag := range []string{
		"0.5.0", "v0.5", "v0.5.0-alpha.1", "v0.5.0-beta", "v0.5.0-Beta.1",
		"v0.5.0-rc", "v0.5.0-rc.1.2", "v0.5.0+rc.1", "v0.5.0-RC.1", "latest", "v0.5.0x",
	} {
		if matches(tag) {
			t.Errorf("%s runs the release", tag)
		}
	}
	verify := runs(w.Jobs["verify"])
	if !strings.Contains(verify, `=~ ^v[0-9]+\.[0-9]+\.[0-9]+(-(beta|rc)\.[1-9][0-9]*)?$ ]]`) {
		t.Error("verify does not refuse a tag that is no vX.Y.Z, vX.Y.Z-beta.N or vX.Y.Z-rc.N")
	}
	if !strings.Contains(verify, `git/tags/$tag" --jq .message`) {
		t.Error("verify does not take a pre-release's notes from its tag")
	}
	if !strings.Contains(runs(w.Jobs["publish"]), `if [[ "$VERSION" == *-* ]]; then kind=(--prerelease --latest=false)`) {
		t.Error("publish does not make a beta or a candidate a pre-release that is never latest")
	}
}

// A pre-release's notes, a beta's or a candidate's, are its tag's message
// without the version line and without the trailing signature block
// alone: a PEM-like line in the notes stays. The step runs here with a
// gh that answers as GitHub's API after --jq.
func TestReleaseNotesOfAPreReleaseKeepAllButTheSignature(t *testing.T) {
	var script string
	for _, step := range loadRelease(t).Jobs["verify"].Steps {
		if step.Name == "Release notes" {
			script = step.Run
		}
	}
	if script == "" {
		t.Fatal("verify has no step Release notes")
	}
	notes := "By hand.\n\n### Added\n\n- a key in the form\n-----BEGIN PUBLIC KEY-----\n- the end\n"
	for name, signature := range map[string]string{
		"unsigned": "",
		"PGP":      "-----BEGIN PGP SIGNATURE-----\n\nabc\n-----END PGP SIGNATURE-----\n",
		"SSH":      "-----BEGIN SSH SIGNATURE-----\nabc\n-----END SSH SIGNATURE-----\n",
	} {
		for _, version := range []string{"v1.0.0-beta.1", "v1.0.0-rc.1"} {
			t.Run(name+" "+version, func(t *testing.T) { runNotesStep(t, script, version, notes, signature) })
		}
	}
}

// runNotesStep runs the step Release notes for a tag of version whose
// message is the notes and the signature, and checks the notes it wrote.
func runNotesStep(t *testing.T, script, version, notes, signature string) {
	t.Helper()
	dir, bin := t.TempDir(), t.TempDir()
	message := filepath.Join(bin, "message")
	if err := os.WriteFile(message, []byte(version+"\n\n"+notes+signature), 0o600); err != nil {
		t.Fatal(err)
	}
	gh := "#!/bin/sh\ncase \"$2\" in */git/ref/tags/*) echo abc123 ;; */git/tags/abc123) cat " + message + " ;; *) exit 1 ;; esac\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(gh), 0o700); err != nil { // #nosec G306 -- a test's stand-in, run by the test
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "bash", "-e", "-c", script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "VERSION="+version, "GITHUB_REPOSITORY=o/aiyori",
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	got, err := os.ReadFile(filepath.Join(dir, "build", "release-notes.md"))
	if err != nil || !strings.HasPrefix(string(got), notes+"\n---\n") {
		t.Errorf("notes (%v):\n%s", err, got)
	}
}

// A version is released once, but an attempt that failed between its image
// tags and its GitHub release can be run again: the tags are then on this
// run's own images. Another run's image, a release and an answer that is
// no answer stop it. The step runs here with a gh and a docker that answer
// as GitHub and the registry do.
func TestReleaseGoesOnAfterAFailedAttempt(t *testing.T) {
	var script string
	for _, step := range loadRelease(t).Jobs["publish"].Steps {
		if step.Name == "The version is not released yet" {
			script = step.Run
		}
	}
	if script == "" {
		t.Fatal("publish has no step The version is not released yet")
	}
	const noRelease, noTag = "echo 'release not found' >&2; exit 1", "echo 'ERROR: ghcr.io/o/image:v1.0.0: not found' >&2; exit 1"
	const own = `case "$4" in *aiyori-web:*) echo sha256:web ;; *aiyori-postgres:*) echo sha256:postgres ;; *) echo sha256:api ;; esac`
	for name, c := range map[string]struct {
		release, tag string
		ok           bool
	}{
		"first attempt":          {noRelease, noTag, true},
		"images tagged by it":    {noRelease, own, true},
		"another run's images":   {noRelease, "echo sha256:other", false},
		"released":               {"echo v1.0.0", own, false},
		"GitHub does not answer": {"echo 'HTTP 502' >&2; exit 1", noTag, false},
		"no registry answer":     {noRelease, "echo timeout >&2; exit 1", false},
	} {
		t.Run(name, func(t *testing.T) {
			bin := t.TempDir()
			for tool, answer := range map[string]string{"gh": c.release, "docker": c.tag} {
				// #nosec G306 -- a test's stand-in, run by the test
				if err := os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\n"+answer+"\n"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.CommandContext(t.Context(), "bash", "-e", "-c", script)
			cmd.Env = append(os.Environ(), "VERSION=v1.0.0", "GITHUB_REPOSITORY=o/aiyori",
				"API=ghcr.io/o/aiyori@sha256:api", "WEB=ghcr.io/o/aiyori-web@sha256:web", "POSTGRES=ghcr.io/o/aiyori-postgres@sha256:postgres",
				"REGISTRY=ghcr.io/o", "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			out, err := cmd.CombinedOutput()
			if (err == nil) != c.ok {
				t.Errorf("%v, want ok %v\n%s", err, c.ok, out)
			}
		})
	}
}

// The deploy bundle names its release, by which deploy.sh restore refuses
// to run an older one a backup names: git archive writes the tag into it.
func TestReleaseBundleNamesItsRelease(t *testing.T) {
	if !strings.Contains(runs(loadRelease(t).Jobs["publish"]), `archive --format=tar "$GITHUB_SHA" deploy`) {
		t.Fatal("publish does not make the bundle with git archive")
	}
	dir := t.TempDir()
	for _, file := range []string{".gitattributes", "deploy/bundle-version"} {
		raw, err := fs.ReadFile(openRoot(t).FS(), file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, file), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out, err := exec.CommandContext(t.Context(), "bash", "-e", "-o", "pipefail", "-c", `cd "$1"
export GIT_CONFIG_GLOBAL=/dev/null GIT_AUTHOR_NAME=a GIT_AUTHOR_EMAIL=a@b GIT_COMMITTER_NAME=a GIT_COMMITTER_EMAIL=a@b
git init -q . && git add . && git commit -q -m x && git tag v9.8.7 && git tag other
git archive --format=tar HEAD deploy | tar -xOf - deploy/bundle-version`, "bash", dir).CombinedOutput()
	if err != nil || string(out) != "v9.8.7\n" {
		t.Errorf("bundle-version %q, %v", out, err)
	}
}

// CI compares every generated file, by the Makefile's one list of them.
func TestCIChecksWhatMakeGenerates(t *testing.T) {
	commands := runs(loadWorkflow(t, ".github/workflows/ci.yml").Jobs["go-test"])
	if !strings.Contains(commands, "make check-generated-go") || strings.Contains(commands, "git diff") {
		t.Errorf("the Go job does not check generated code by the Makefile's list:\n%s", commands)
	}
}

// githubFilter is a tag filter of a workflow as GitHub matches it
// against the whole tag: * any characters but /, ** any characters, + and
// ? one or more and at most one of the character before, [...] a class,
// everything else (the dot too) itself.
func githubFilter(pattern string) *regexp.Regexp {
	var re strings.Builder
	re.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; c {
		case '*':
			if strings.HasPrefix(pattern[i:], "**") {
				re.WriteString(".*")
				i++
			} else {
				re.WriteString("[^/]*")
			}
		case '+', '?':
			re.WriteByte(c)
		case '[':
			end := strings.IndexByte(pattern[i:], ']')
			re.WriteString(pattern[i : i+end+1])
			i += end
		default:
			re.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	re.WriteString("$")
	return regexp.MustCompile(re.String())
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
