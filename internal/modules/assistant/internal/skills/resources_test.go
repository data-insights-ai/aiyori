// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package skills_test

import (
	"errors"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
)

func withMetadata(lines string) []skills.File {
	return []skills.File{{Path: "SKILL.md", Content: []byte("---\nname: convert\ndescription: Converts.\nmetadata:\n" + lines + "---\nBody.")}}
}

// A skill registers what one run of its scripts needs; what it leaves
// out is the default, and what cannot be read or is out of bounds
// refuses it.
func TestASkillRegistersWhatARunNeeds(t *testing.T) {
	cases := map[string]runs.Resources{
		"  network: offline\n":                          runs.DefaultResources,
		"  cpu: 2\n  memory: 1Gi\n  timeout: 2m\n":      {CPUMillis: 2000, MemoryMiB: 1024, Timeout: 2 * time.Minute},
		"  cpu: 250m\n  memory: 128Mi\n  timeout: 90\n": {CPUMillis: 250, MemoryMiB: 128, Timeout: 90 * time.Second},
		"  cpu: \"0.1\"\n  memory: 64\n":                {CPUMillis: 100, MemoryMiB: 64, Timeout: time.Minute},
	}
	for metadata, want := range cases {
		m, _, err := skills.Parse(withMetadata(metadata))
		if err != nil || m.Resources != want {
			t.Errorf("%q: %+v, %v", metadata, m.Resources, err)
		}
	}
	for _, metadata := range []string{
		"  cpu: 8\n", "  cpu: 50m\n", "  cpu: lots\n", "  memory: 16Gi\n", "  memory: 32Mi\n", "  memory: 1Ti\n",
		"  timeout: 1h\n", "  timeout: 1500ms\n", "  timeout: 0\n",
	} {
		var invalid *skills.Invalid
		if _, _, err := skills.Parse(withMetadata(metadata)); !errors.As(err, &invalid) || invalid.Reason != skills.ReasonResources {
			t.Errorf("%q: %v", metadata, err)
		}
	}
}
