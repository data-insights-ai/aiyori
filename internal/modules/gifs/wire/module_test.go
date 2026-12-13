// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/gifs/wire"
)

// The module seals the key under SECRETS_KEK and calls out through the
// egress client: a core without them does not build it.
func TestTheModuleNeedsTheSecretsKeyAndTheEgressClient(t *testing.T) {
	core := moduletest.Core(t)
	core.Secrets = nil
	if _, err := wire.Module().Configure(&module.Env{})(core); err == nil {
		t.Error("built without SECRETS_KEK")
	}
	if p, err := wire.Module().Configure(&module.Env{})(moduletest.Core(t)); err != nil || p.Personal.Keeps() {
		t.Errorf("provides %+v, %v", p, err)
	}
}
