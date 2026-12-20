// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package skills

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// The keys of SKILL.md's metadata that register what one run of the
// skill's scripts needs (docs/explanation/agent-tools.md).
const (
	cpuKey     = "cpu"
	memoryKey  = "memory"
	timeoutKey = "timeout"
)

// resources reads what a run needs, the defaults for what is absent; a
// value that cannot be read or is out of bounds refuses the skill, so
// what an admin approves is what runs.
func resources(values map[string]any) (runs.Resources, error) {
	r := runs.DefaultResources
	lo, hi := runs.MinResources, runs.MaxResources
	read := []struct {
		key   string
		parse func(string) (int64, bool)
		least int64
		most  int64
		into  func(int64)
	}{
		{cpuKey, cpuMillis, int64(lo.CPUMillis), int64(hi.CPUMillis), func(n int64) { r.CPUMillis = int(n) }},
		{memoryKey, memoryMiB, int64(lo.MemoryMiB), int64(hi.MemoryMiB), func(n int64) { r.MemoryMiB = int(n) }},
		{timeoutKey, seconds, int64(lo.Timeout / time.Second), int64(hi.Timeout / time.Second), func(n int64) {
			r.Timeout = time.Duration(n) * time.Second
		}},
	}
	for _, f := range read {
		v, present := values[f.key]
		if !present {
			continue
		}
		n, ok := f.parse(strings.TrimSpace(fmt.Sprint(v)))
		if !ok || n < f.least || n > f.most {
			return runs.Resources{}, invalid(ReasonResources, "metadata."+f.key)
		}
		f.into(n)
	}
	return r, nil
}

// cpuMillis reads cores ("0.5", "2") or millicores ("500m").
func cpuMillis(s string) (int64, bool) {
	if m, ok := strings.CutSuffix(s, "m"); ok {
		n, err := strconv.ParseInt(m, 10, 64)
		return n, err == nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return int64(math.Round(f * 1000)), true
}

// memoryMiB reads "512Mi", "1Gi" or a number of MiB.
func memoryMiB(s string) (int64, bool) {
	unit := int64(1)
	if g, ok := strings.CutSuffix(s, "Gi"); ok {
		s, unit = g, 1024
	} else {
		s = strings.TrimSuffix(s, "Mi")
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n > math.MaxInt64/unit {
		return 0, false
	}
	return n * unit, true
}

// seconds reads a duration ("90s", "2m") or a number of seconds, in whole
// seconds.
func seconds(s string) (int64, bool) {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, true
	}
	d, err := time.ParseDuration(s)
	if err != nil || d%time.Second != 0 {
		return 0, false
	}
	return int64(d / time.Second), true
}

// resourcesText is what the audit log records of a skill's resources.
func resourcesText(r runs.Resources) string {
	return fmt.Sprintf("cpu=%dm memory=%dMi timeout=%s", r.CPUMillis, r.MemoryMiB, r.Timeout)
}
