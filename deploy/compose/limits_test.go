// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/deploy/compose/composefile"
)

// memLimit is a service's memory limit: a size, or one an operator sets
// with a default.
var memLimit = regexp.MustCompile(`^(\d+[mg]|\$\{[A-Z]+_MEMORY:-\d+[mg]\})$`)

// cpuLimit is a number of CPUs of at most 4, so the stack starts on a
// 4-CPU machine too (Docker refuses a limit above the host's CPUs), or a
// variable that defaults to one.
var cpuLimit = regexp.MustCompile(`^(0\.\d+|[1-4](\.\d+)?|\$\{[A-Z]+_CPUS:-[1-4]\})$`)

// checkLimits: every service has a memory and a CPU limit, and a Go
// service of ours a GOMEMLIMIT that fits its memory limit.
func checkLimits(t *testing.T, s composefile.Service) {
	t.Helper()
	if !memLimit.MatchString(s.MemLimit) {
		t.Errorf("memory limit %q, want mem_limit such as 256m or ${NAME_MEMORY:-1g}", s.MemLimit)
	}
	if !cpuLimit.MatchString(s.CPUs) {
		t.Errorf("CPU limit %q, want cpus such as 0.5 or ${NAME_CPUS:-2}, at most 4", s.CPUs)
	}
	if s.Image == "${AIYORI_IMAGE:-aiyori:dev}" || s.Image == "${AIYORI_WEB_IMAGE:-aiyori-web:dev}" {
		checkGoMemoryLimit(t, s)
	}
}

// checkGoMemoryLimit: a Go service of ours, and web (Caddy), sets GOMEMLIMIT, by default
// 80 to 90% of its mem_limit's default, so its collector works harder
// before the kernel kills it and the heap's limit stays below the cap.
func checkGoMemoryLimit(t *testing.T, s composefile.Service) {
	t.Helper()
	unset := func(string) (string, bool) { return "", false }
	limit, soft := size(composefile.Interpolate(s.MemLimit, unset)), size(s.Env(unset)["GOMEMLIMIT"])
	if soft < limit*8/10 || soft > limit*9/10 {
		t.Errorf("GOMEMLIMIT %q against mem_limit %q: want 80 to 90%% of it", s.Environment["GOMEMLIMIT"], s.MemLimit)
	}
}

// size reads a mem_limit (64m, 1g) or a GOMEMLIMIT (54MiB) in bytes, 0
// for anything else.
func size(text string) int64 {
	units := map[string]int64{"m": 1 << 20, "g": 1 << 30, "MiB": 1 << 20, "GiB": 1 << 30}
	for unit, factor := range units {
		if number, ok := strings.CutSuffix(text, unit); ok {
			if n, err := strconv.ParseInt(number, 10, 64); err == nil {
				return n * factor
			}
		}
	}
	return 0
}

// start refuses before Compose when a *_CPUS limit, by its default or as
// .env sets it, exceeds the CPUs Docker has: Docker would refuse that
// container midway through `up`.
func TestStartRefusesACPULimitAboveTheHosts(t *testing.T) {
	t.Parallel()
	origin, _ := originRepo(t)
	bin := releaseShims(t, origin, nil)
	spec, err := os.ReadFile("compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		cpus, env, refused string
	}{
		"defaults on 8 CPUs":    {cpus: "8"},
		"defaults on 2 CPUs":    {cpus: "2", refused: "POSTGRES_CPUS=4 API_CPUS=4"},
		"lowered on 2 CPUs":     {cpus: "2", env: "POSTGRES_CPUS=2\nAPI_CPUS=1.5\n"},
		"one raised on 8 CPUs":  {cpus: "8", env: "API_CPUS=12\n", refused: "API_CPUS=12"},
		"Docker names no count": {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root, host := newHost(t, "OLD")
			writeFile(t, filepath.Join(host, "compose.yaml"), string(spec))
			writeFile(t, filepath.Join(host, ".env"), c.env)
			cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "start")
			cmd.Env = append(hostEnv(bin), "DOCKER_CPUS="+c.cpus)
			out, err := cmd.CombinedOutput()
			if (err != nil) != (c.refused != "") || !strings.Contains(string(out), c.refused) {
				t.Errorf("start: %v, want refused for %q:\n%s", err, c.refused, out)
			}
			if _, statErr := os.Stat(filepath.Join(root, "compose-calls")); c.refused != "" && statErr == nil {
				t.Error("ran Compose with a CPU limit Docker refuses")
			}
		})
	}
}
