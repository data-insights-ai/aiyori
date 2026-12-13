// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A new host has only the release's deploy/ bundle, unpacked into an
// empty directory: no git checkout and no Makefile. This repository's
// deploy/, bundled as the release workflow does, installs the release
// from there, and refuses to install over a host that has secrets.
func TestDeployInstallsFromTheReleasedBundle(t *testing.T) {
	origin, sha := originRepo(t)
	bundle := filepath.Join(t.TempDir(), "deploy.tar.gz")
	run(t, "../..", "tar", "-czf", bundle, "--exclude", ".state", "--exclude", ".env*", "deploy")
	data, err := os.ReadFile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	run(t, root, "tar", "-xzf", bundle)
	files := releaseFiles("v1.0.0", imagesEnv("new"), certificate("v1.0.0", sha["a"]))
	files["deploy-v1.0.0.tar.gz"] = string(data)
	bin := releaseShims(t, origin, map[string]map[string]string{"v1.0.0": files})
	host := filepath.Join(root, "deploy", "compose")
	writeFile(t, filepath.Join(host, ".env"), "PUBLIC_HOST=chat.example.org\n")
	log := filepath.Join(t.TempDir(), "docker.log")

	install := func() (string, error) {
		cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "install", "v1.0.0")
		cmd.Dir = root
		cmd.Env = append(hostEnv(bin), "DOCKER_LOG="+log)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	out, err := install()
	if err != nil || !strings.Contains(out, "installed: v1.0.0") {
		t.Fatalf("install: %v\n%s", err, out)
	}
	assertFile(t, filepath.Join(host, ".env"), "PUBLIC_HOST=chat.example.org\n"+imagesEnv("new"))
	if _, err := os.Stat(filepath.Join(host, ".state", "secrets", "storage_encryption_key")); err != nil {
		t.Errorf("no secrets: %v", err)
	}
	started, err := os.ReadFile(log)
	if err != nil || !strings.Contains(string(started), "compose -f "+filepath.Join(host, "compose.yaml")+" up -d --wait\n") {
		t.Errorf("did not start the stack: %v\n%s", err, started)
	}

	out, err = install()
	if err == nil || !strings.Contains(out, "runs Aiyori already") {
		t.Errorf("installed over a running host: %v\n%s", err, out)
	}
}
