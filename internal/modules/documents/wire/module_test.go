// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/wire"
)

// The module answers its operations, keeps a document's message for chat
// and for legal holds, and declares its personal data and the limiter it asks for.
func TestTheModuleProvidesItsParts(t *testing.T) {
	m := wire.Module()
	p, err := m.Configure(&module.Env{})(moduletest.Core(t))
	if err != nil || p.API == nil || p.Ports.Attached == nil || p.Held == nil || p.Personal.Retain == nil || !p.Personal.Keeps() || p.Texts == nil {
		t.Errorf("provides %+v, %v", p, err)
	}
	w, err := m.Work(&module.Env{})(moduletest.Core(t))
	if err != nil || w.Texts == nil {
		t.Errorf("works %+v, %v; the assistants search there", w, err)
	}
	if len(m.Limits) != 1 || m.Limits[0].Name != documents.CommitLimiter || m.Limits[0].Count != documents.CommitsPerMinute {
		t.Errorf("limits %+v", m.Limits)
	}
}
