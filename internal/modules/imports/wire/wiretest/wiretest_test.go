// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wiretest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji/emojitest"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/wire/wiretest"
)

// The module in memory is the module: its name and schema, its operations
// with the emoji module's service, and its round in the work role.
func TestTheModuleInMemoryIsTheModule(t *testing.T) {
	m := wiretest.Module()
	core := moduletest.Core(t)
	core.Needed = map[string]any{emoji.ModuleName: emoji.NewService(emoji.Ports{Store: emojitest.NewStore()})}
	p, err := m.Configure(&module.Env{})(core)
	if m.Name != wire.Name || m.Schema == nil || err != nil || p.API == nil || !p.Personal.Keeps() {
		t.Fatalf("module %s, provides %+v, %v", m.Name, p, err)
	}
	if w, err := m.Work(&module.Env{})(moduletest.Core(t)); err != nil || w.Register == nil {
		t.Errorf("works %+v, %v", w, err)
	}
}
