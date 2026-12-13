// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
)

// The fragment's x-body-limit on a skill's files fits the largest skill in
// base64 and the JSON around it (64 KiB, the api's default body).
func TestASkillsBodyLimitFitsItsLargestFiles(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	want := float64((skills.MaxSize+2)/3*4 + 64<<10)
	for _, path := range []string{"/skills", "/skills/{skillId}/files"} {
		item := spec.Paths.Find(path)
		if item == nil {
			t.Fatalf("the contract has no %s", path)
		}
		for method, op := range item.Operations() {
			if method == "GET" || method == "DELETE" {
				continue
			}
			if got, _ := op.Extensions["x-body-limit"].(float64); got != want {
				t.Errorf("%s %s: x-body-limit %v, want %v", method, path, got, want)
			}
		}
	}
}
