// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation/wire"
)

// The module seals the key under SECRETS_KEK and calls out through the
// egress client: a core without them does not build it.
func TestTheModuleNeedsTheSecretsKeyAndTheEgressClient(t *testing.T) {
	core := moduletest.Core(t)
	core.Secrets = nil
	if _, err := wire.Module().Configure(&module.Env{})(core); err == nil {
		t.Error("built without SECRETS_KEK")
	}
	if p, err := wire.Module().Configure(&module.Env{})(moduletest.Core(t)); err != nil || p.Personal.Keeps() || p.API == nil {
		t.Errorf("provides %+v, %v", p, err)
	}
}

// The service's time is a setting, bounded by the operation's own.
func TestTheTimeoutIsBounded(t *testing.T) {
	t.Setenv("DICTATION_TIMEOUT", "5m")
	env := &module.Env{}
	wire.Module().Configure(env)
	if env.Err() == nil {
		t.Error("a timeout past the operation's was taken")
	}
}
