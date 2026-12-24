// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package features_test

import (
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
)

func built(t *testing.T) []module.Built {
	t.Helper()
	b, err := module.BuildAll(features.List(), &module.Env{}, moduletest.Core(t))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Every listed module builds on a core of fakes and declares what the
// core relies on: its personal data, a name used once.
func TestEveryModuleBuilds(t *testing.T) { built(t) }

// stagedPart is a module's personal-data part and when it erases.
type stagedPart struct {
	module string
	stage  module.Stage
}

// The parts compliance erases, in their order: a module that writes as
// the person (a scheduled message posts as them, a reminder notifies them, imports
// writes their messages)
// erases before chat (StageActing). A new module adds its line here after
// choosing its stage (docs/adr/0018-feature-modules.md).
var erasureOrder = []stagedPart{
	{"drafts", module.StageData},
	{"reminders", module.StageActing},
	{"scheduledmessages", module.StageActing},
	{"memory", module.StageData},
	{"invocations", module.StageData},
	{"assistant", module.StageData},
	{"connectors", module.StageData},
	{"emoji", module.StageData},
	{"imports", module.StageActing},
	{"groups", module.StageData},
	{"delivery", module.StageData},
	{"integrations", module.StageActing},
	{"meetings", module.StageActing},
	{"shares", module.StageActing},
	{"holds", module.StageData},
	{"encryption", module.StageData},
	{"datasets", module.StageData},
	{"workflows", module.StageActing},
	{"templates", module.StageActing},
	{"documents", module.StageData},
}

func TestTheModulesErasureOrderIsPinned(t *testing.T) {
	var got []stagedPart
	for _, b := range built(t) {
		if b.Personal.Keeps() {
			got = append(got, stagedPart{b.Name, b.Personal.Stage})
		}
	}
	if !slices.Equal(got, erasureOrder) {
		t.Errorf("parts %v, pinned %v", got, erasureOrder)
	}
}
