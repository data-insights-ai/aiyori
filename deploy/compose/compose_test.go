// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/deploy/compose/composefile"
)

// config is the shape of `docker compose config`: postgres depends on
// certs, whose image `config --images postgres` prints as well, and a
// volume has the service's name.
const config = `name: aiyori
services:
  certs:
    command:
      - certs
    image: aiyori:dev
  migrate:
    depends_on:
      certs:
        condition: service_completed_successfully
    image: "ghcr.io/example/aiyori@sha256:0123"
  postgres:
    depends_on:
      certs:
        condition: service_completed_successfully
    image: aiyori-postgres:dev
  web:
    image: aiyori-web:dev
volumes:
  postgres:
    name: aiyori_postgres
x-hardened:
  image: not-a-service
`

func composeImage(t *testing.T, input, service string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "bash", "-c", `. ./compose.sh && compose_image "$1"`, "bash", service)
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.Output()
	return string(out), err
}

// compose_image prints exactly the service's own image.
func TestComposeImageReadsOneServicesImage(t *testing.T) {
	t.Parallel()
	for service, want := range map[string]string{
		"postgres": "aiyori-postgres:dev\n",
		"migrate":  "ghcr.io/example/aiyori@sha256:0123\n",
	} {
		got, err := composeImage(t, config, service)
		if err != nil || got != want {
			t.Errorf("%s: %q, %v; want %q", service, got, err, want)
		}
	}
}

// Anything but one image fails: an unknown service, a service without
// one, two images, and the list `config --images postgres` prints.
func TestComposeImageFailsUnlessOneImage(t *testing.T) {
	t.Parallel()
	for name, input := range map[string]string{
		"unknown service": strings.Replace(config, "  postgres:\n    depends_on", "  db:\n    depends_on", 1),
		"no image":        strings.Replace(config, "    image: aiyori-postgres:dev\n", "", 1),
		"two images":      strings.Replace(config, "    image: aiyori-postgres:dev\n", "    image: a\n    image: b\n", 1),
		"--images output": "aiyori:dev\naiyori-postgres:dev\n",
	} {
		if got, err := composeImage(t, input, "postgres"); err == nil {
			t.Errorf("%s: %q without an error", name, got)
		}
	}
}

// compose adds traefik.yaml exactly on a host whose .env gives
// TRAEFIK_NETWORK a value: without it, web would publish Traefik's port 443
// itself and fail to start, as it did on a deploy. It runs in a POSIX sh.
func TestComposeAddsTheTraefikOverlayWhereTheHostIsBehindTraefik(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\necho \"$AIYORI_STATE $*\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	const behind = "H/.state compose -f H/compose.yaml -f H/traefik.yaml up -d\n"
	const alone = "H/.state compose -f H/compose.yaml up -d\n"
	for env, want := range map[string]string{
		"PUBLIC_HOST=chat.example.org\nTRAEFIK_NETWORK=routingnet\n":  behind,
		"TRAEFIK_NETWORK=\"routingnet\"\n":                            behind,
		"export TRAEFIK_NETWORK=routingnet\n":                         behind,
		"TRAEFIK_NETWORK=routingnet\nTRAEFIK_NETWORK=\n":              alone,
		"TRAEFIK_NETWORK=\"\"\n":                                      alone,
		"PUBLIC_HOST=chat.example.org\n#TRAEFIK_NETWORK=routingnet\n": alone,
		"": alone,
	} {
		here := t.TempDir()
		if env != "" {
			if err := os.WriteFile(filepath.Join(here, ".env"), []byte(env), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.CommandContext(t.Context(), "sh", "-c", `here=$1; . ./compose.sh && compose up -d`, "sh", here)
		cmd.Env = append(os.Environ(), "PATH="+bin+":/usr/bin:/bin", "AIYORI_STATE=")
		out, err := cmd.Output()
		if got := strings.ReplaceAll(string(out), here, "H"); err != nil || got != want {
			t.Errorf("%q: %q, %v; want %q", env, got, err, want)
		}
	}
}

// Every script that runs Compose goes through compose, so none can leave
// the overlay out.
func TestScriptsRunComposeOnlyThroughCompose(t *testing.T) {
	t.Parallel()
	for _, script := range []string{"deploy.sh", "backup.sh", "restore-test.sh"} {
		b, err := os.ReadFile(script)
		if err != nil {
			t.Fatal(err)
		}
		if s := string(b); strings.Contains(s, "docker compose") || !strings.Contains(s, `. "$here/compose.sh"`) {
			t.Errorf("%s runs docker compose itself", script)
		}
	}
}

// A host without .env runs Compose without the overlay, also in the
// scripts' bash with errexit and pipefail, where a failed read of the
// missing file would end the script without a word.
func TestComposeRunsWithoutAnEnvFileUnderPipefail(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\necho \"$*\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	here := t.TempDir()
	cmd := exec.CommandContext(t.Context(), "bash", "-c", `set -euo pipefail; here=$1; . ./compose.sh; compose up -d; echo reached`, "bash", here)
	cmd.Env = append(os.Environ(), "PATH="+bin+":/usr/bin:/bin")
	out, err := cmd.CombinedOutput()
	if want := "compose -f " + here + "/compose.yaml up -d\nreached\n"; err != nil || string(out) != want {
		t.Errorf("%q, %v; want %q", out, err, want)
	}
}

// A release replaces the files of deploy/compose that services mount, and
// a running container keeps the file it started with, so a changed
// redis.conf or pg_hba.conf would never reach it. Each such service labels
// the sum of its mounted files, which compose computes: a changed file
// changes the label, and `up` recreates the service.
func TestServicesRecreateWhenAMountedFileChanges(t *testing.T) {
	t.Parallel()
	f, err := composefile.Load("compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\nenv\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	label := regexp.MustCompile(`^\$\{(AIYORI_MOUNTS_[A-Z]+):-\}$`)
	for name, s := range f.Services {
		for _, source := range mountedFiles(s) {
			m := label.FindStringSubmatch(s.Labels["aiyori.mounted-files"])
			if m == nil {
				t.Errorf("%s mounts %s but has no label aiyori.mounted-files: ${AIYORI_MOUNTS_<NAME>:-}", name, source)
				break
			}
			b, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			here := t.TempDir()
			if before, after := mountSum(t, bin, here, source, b, m[1]), mountSum(t, bin, here, source, append(b, 0x0a), m[1]); before == "" || before == after {
				t.Errorf("%s: a change of %s leaves %s at %q", name, source, m[1], before)
			}
		}
	}
}

// mountedFiles are the files of deploy/compose that s mounts.
func mountedFiles(s composefile.Service) []string {
	var files []string
	for _, v := range s.Volumes {
		if source, _, _ := strings.Cut(v, ":"); strings.HasPrefix(source, "./") {
			files = append(files, source)
		}
	}
	return files
}

// mountSum writes content to source under here and is the value compose
// gives the variable name there.
func mountSum(t *testing.T, bin, here, source string, content []byte, name string) string {
	t.Helper()
	copied := filepath.Join(here, source)
	if err := os.MkdirAll(filepath.Dir(copied), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copied, content, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "bash", "-c", `set -euo pipefail; here=$1; . ./compose.sh; compose up -d`, "bash", here)
	cmd.Env = append(os.Environ(), "PATH="+bin+":/usr/bin:/bin")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(out)) {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), name+"="); ok {
			return value
		}
	}
	return ""
}

// What a person types goes through compose too: the Makefile's COMPOSE
// and DEMO and the COMPOSE and DEMO of deploy/OPERATIONS.md call the
// wrapper ./compose, never docker compose itself, so the mounted files'
// checksums (aiyori.mounted-files) are the scripts' and a typed `up`
// recreates nothing that did not change.
func TestTypedCommandsRunComposeThroughTheWrapper(t *testing.T) {
	t.Parallel()
	for file, lines := range map[string]*regexp.Regexp{
		"../../Makefile":   regexp.MustCompile(`(?m)^(?:COMPOSE|DEMO) := .*$`),
		"../OPERATIONS.md": regexp.MustCompile(`(?m)^(?:DEMO=")?(?:AIYORI_STATE=\S+ )?\S*docker compose.*$|^\S*deploy/compose/compose\b.*$`),
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		found := lines.FindAllString(string(b), -1)
		if len(found) == 0 {
			t.Errorf("%s defines no COMPOSE", file)
		}
		for _, line := range found {
			if strings.Contains(line, "docker compose") || !strings.Contains(line, "deploy/compose/compose ") && !strings.HasSuffix(line, "deploy/compose/compose") {
				t.Errorf("%s: %q runs docker compose without deploy/compose/compose", file, line)
			}
		}
	}
	// The wrapper computes what compose computes.
	bin := t.TempDir()
	err := os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\nenv | grep '^AIYORI_MOUNTS_REDIS=' | grep -v '=$'\necho \"$*\"\n"), 0o700)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "./compose", "ps")
	cmd.Env = append(os.Environ(), "PATH="+bin+":/usr/bin:/bin")
	out, err := cmd.Output()
	here, _ := os.Getwd()
	if err != nil || !strings.HasPrefix(string(out), "AIYORI_MOUNTS_REDIS=") || !strings.HasSuffix(string(out), "compose -f "+here+"/compose.yaml ps\n") {
		t.Errorf("./compose ps: %q, %v", out, err)
	}
}
