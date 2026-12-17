// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Memory keeps a rejected proposal so that the run which proposed it
// cannot bring it back by proposing it again. A run can retry its entry
// step for as long as it is open, so a rejection pruned before every run
// that could read it has ended would let the proposal come back.
func TestRejectionsOutliveEveryRun(t *testing.T) {
	if workflows.RunTimeout >= memory.KeepRejections {
		t.Errorf("runs stay open %v, rejections are kept %v; they must outlive every run", workflows.RunTimeout, memory.KeepRejections)
	}
}
