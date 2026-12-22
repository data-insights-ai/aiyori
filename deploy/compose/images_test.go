// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A release's images.env comes from the network: deploy.sh takes it only
// as exactly the three images by digest and never runs what it holds
// (deploy/OPERATIONS.md, Deploy a release).
func TestDeployRefusesACraftedImagesEnv(t *testing.T) {
	t.Parallel()
	digest := "@sha256:" + strings.Repeat("0", 64)
	good := "AIYORI_IMAGE=ghcr.io/o/aiyori" + digest + "\n" +
		"AIYORI_WEB_IMAGE=ghcr.io/o/aiyori-web" + digest + "\n" +
		"AIYORI_POSTGRES_IMAGE=ghcr.io/o/aiyori-postgres" + digest + "\n"
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	for name, content := range map[string]string{
		"a command":           good + "touch " + marker + "\n",
		"a substitution":      strings.Replace(good, "ghcr.io/o/aiyori@", "$(touch "+marker+")@", 1),
		"another variable":    good + "repository=evil/fork\n",
		"an image by tag":     strings.Replace(good, "aiyori-web"+digest, "aiyori-web:latest", 1),
		"an image twice":      good + "AIYORI_IMAGE=ghcr.io/o/other" + digest + "\n",
		"an image missing":    strings.SplitAfterN(good, "\n", 2)[1],
		"an empty line":       good + "\n",
		"a trailing argument": strings.Replace(good, digest+"\n", digest+" --insecure\n", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if out, err := checkImages(t, dir, content); err == nil {
				t.Errorf("accepted:\n%s", out)
			}
			if _, err := os.Stat(marker); err == nil {
				t.Fatal("deploy.sh ran a command from images.env")
			}
		})
	}
	out, err := checkImages(t, dir, good)
	if err != nil || out != good {
		t.Errorf("the release workflow's images.env: %v\n%s", err, out)
	}
}

func checkImages(t *testing.T, dir, content string) (string, error) {
	t.Helper()
	file := filepath.Join(dir, "images.env")
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), "./deploy.sh", "check-images", file).Output()
	return string(out), err
}

// deploy.sh verify refuses before it downloads anything: a tag that is
// not exactly vX.Y.Z, or a directory that is missing or holds files (an
// images.env planted there must not count).
func TestDeployVerifyRefusesBeforeTheNetwork(t *testing.T) {
	t.Parallel()
	empty := t.TempDir()
	planted := t.TempDir()
	if err := os.WriteFile(filepath.Join(planted, "images.env"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// curl, jq and cosign that leave a mark: a refusal must come before any.
	shims := t.TempDir()
	marker := filepath.Join(t.TempDir(), "ran")
	for _, tool := range []string{"curl", "jq", "cosign"} {
		writeScript(t, filepath.Join(shims, tool), "echo \"$0\" >>"+marker+"\n")
	}
	for name, c := range map[string]struct{ tag, dir string }{
		"a tag with a suffix": {"v1.2.3-x", empty},
		"a tag as an option":  {"--help", empty},
		"no directory":        {"v1.2.3", ""},
		"a missing directory": {"v1.2.3", filepath.Join(empty, "none")},
		"a directory in use":  {"v1.2.3", planted},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.CommandContext(t.Context(), "./deploy.sh", "verify", c.tag, c.dir)
			cmd.Env = append(os.Environ(), "PATH="+shims+":/usr/bin:/bin")
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("accepted:\n%s", out)
			}
			if strings.Contains(string(out), "verified") {
				t.Errorf("claims a verification:\n%s", out)
			}
			if ran, err := os.ReadFile(marker); err == nil {
				t.Errorf("ran before refusing: %s", ran)
			}
		})
	}
}

// deploy.sh verify needs cosign v3 or later: cosign 2 finds no signature
// the release workflow's cosign v3 stored, and a distribution's build
// names no version. It refuses those before it asks the network: curl
// only leaves a mark here.
func TestDeployVerifyNeedsCosignV3(t *testing.T) {
	t.Parallel()
	for version, ok := range map[string]bool{
		"v3.0.2": true, "v3.1.0-rc.1": true, "v10.0.0": true,
		"v2.5.0": false, "2.5.0": false, "devel": false, "": false, "vx.0.0": false,
	} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			bin := releaseShims(t, "", nil)
			marker := filepath.Join(t.TempDir(), "curl.log")
			writeScript(t, filepath.Join(bin, "curl"), "echo \"$*\" >>"+marker+"\nexit 22\n")
			cmd := exec.CommandContext(t.Context(), "./deploy.sh", "verify", "v1.0.0", t.TempDir())
			cmd.Env = append(hostEnv(bin), "COSIGN_VERSION="+version)
			out, _ := cmd.CombinedOutput()
			refused := strings.Contains(string(out), "verify needs cosign v3 or later")
			if refused == ok {
				t.Errorf("cosign %q: refused %v, want %v:\n%s", version, refused, !ok, out)
			}
			_, err := os.Stat(marker)
			asked := err == nil
			if asked == refused {
				t.Errorf("cosign %q: refused %v, asked the network %v", version, refused, asked)
			}
		})
	}
}
