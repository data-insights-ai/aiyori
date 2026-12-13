// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/bds421/rho-kit/auth/oauth2/v2"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/connectorstest"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/wire"
)

// Without the connectors module, which keeps the people's Google
// connections and Google's app, or the google module, which signs them
// in, the module is not built.
func TestTheModuleNeedsTheConnectorsAndGoogleModules(t *testing.T) {
	for name, drop := range map[string]string{"connectors": connectors.ModuleName, "google": google.ModuleName} {
		core := coreWithConnectors(t)
		delete(core.Needed, drop)
		if _, err := wire.Module().Configure(&module.Env{})(core); err == nil {
			t.Errorf("built without the %s module", name)
		}
	}
}

// The module seals under SECRETS_KEK and calls out through the egress
// client: a core without one does not build it; with them it starts the
// import worker and the refresh of Google's keys for its pushes, asks
// every Google sign-in for what calls need, and hears when Google's app
// changes.
func TestTheModuleNeedsItsKeysAndTheEgressClient(t *testing.T) {
	for name, drop := range map[string]func(*module.Core){
		"SECRETS_KEK": func(c *module.Core) { c.Secrets = nil }, "egress": func(c *module.Core) { c.Egress = nil },
	} {
		core := coreWithConnectors(t)
		drop(&core)
		if _, err := wire.Module().Configure(&module.Env{})(core); err == nil {
			t.Errorf("built without %s", name)
		}
	}
	var started []string
	core := coreWithConnectors(t)
	core.Background = func(name string, _ func(context.Context) error) { started = append(started, name) }
	p, err := wire.Module().Configure(&module.Env{})(core)
	if err != nil || p.Personal.Stage != module.StageActing || strings.Join(started, ",") != "meeting-imports,google-push-keys" {
		t.Errorf("provides %+v, started %v, %v", p, started, err)
	}
	if p.Hears[connectors.InstallationAppChanged] == nil {
		t.Errorf("hears %v", p.Hears)
	}
	scopes, err := core.Needed[google.ModuleName].(*google.Service).AlsoAsked(t.Context(), false)
	if err != nil || len(scopes) != 1 || !strings.Contains(scopes[0], "meetings") {
		t.Errorf("a sign-in asks for %v, %v", scopes, err)
	}
}

// coreWithConnectors is a core of fakes whose connectors module keeps the
// people's Google connections in memory, with the google module
// (Module.Needs).
func coreWithConnectors(t *testing.T) module.Core {
	t.Helper()
	core := moduletest.Core(t)
	core.Needed = map[string]any{
		connectors.ModuleName: connectors.NewService(connectors.Ports{
			Store: connectorstest.NewConnectors(), States: oauth2.NewMemoryStateStore(), Now: time.Now,
		}),
		google.ModuleName: google.NewService(google.Ports{}),
	}
	return core
}
