// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"context"
	"net/url"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/demo/wire"
)

func TestTheSweepIntervalIsRead(t *testing.T) {
	t.Setenv("DEMO_SWEEP_INTERVAL", "30s")
	var env module.Env
	if s := wire.Settings(&env); env.Err() != nil || s.SweepEvery != 30*time.Second {
		t.Errorf("settings %+v, %v", s, env.Err())
	}
	t.Setenv("DEMO_SWEEP_INTERVAL", "-1s")
	if wire.Settings(&env); env.Err() == nil {
		t.Error("a negative interval was allowed")
	}
}

// signIns stands in for identity's adapter.
type signIns struct{}

func (signIns) UserAgent(context.Context) string { return "" }

func (signIns) SignedIn(identity.SignedIn) api.SignedInJSONResponse {
	return api.SignedInJSONResponse{}
}

// core is a core of identity, in demo mode or not, with compliance's
// erasure and identity's sign-ins, recording the background tasks.
func core(t *testing.T, tasks *[]string, opts ...identity.Option) module.Core {
	t.Helper()
	settings := identity.Settings{PublicURL: &url.URL{Scheme: "https", Host: "demo.example"}, Limits: identitytest.Limits}
	service, err := identity.NewService(identitytest.NewStore(), nil, nil, settings, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return module.Core{
		Identity: service, SignIns: signIns{},
		EraseVisitor: func(context.Context, uuid.UUID) error { return nil },
		Background:   func(name string, _ func(context.Context) error) { *tasks = append(*tasks, name) },
	}
}

func built(t *testing.T, c module.Core) module.Provides {
	t.Helper()
	b, err := module.BuildAll([]module.Module{wire.Module()}, &module.Env{}, c)
	if err != nil {
		t.Fatal(err)
	}
	return b[0].Provides
}

var demoMode = identity.WithDemo(identity.DemoSettings{Language: "en", MaxVisitors: 1})

// Switched off with demo mode: no sweep, no event heard. On, the sweep
// runs and identity's session.ended wakes it.
func TestTheModuleFollowsDemoMode(t *testing.T) {
	var tasks []string
	if p := built(t, core(t, &tasks)); len(tasks) != 0 || p.Hears != nil || p.API == nil {
		t.Errorf("outside demo mode: tasks %v, hears %v", tasks, p.Hears)
	}
	p := built(t, core(t, &tasks, demoMode))
	if len(tasks) != 1 || tasks[0] != "demo-visits" || p.Hears[module.CoreEvent(identity.SessionEnded)] == nil {
		t.Errorf("in demo mode: tasks %v, hears %v", tasks, p.Hears)
	}
	if err := p.Hears[module.CoreEvent(identity.SessionEnded)](t.Context(), nil); err != nil {
		t.Error(err)
	}
}

// In demo mode the build refuses a core whose visitors could not be
// erased or signed in, instead of failing at the first visit.
func TestDemoModeNeedsTheErasureAndTheSignIns(t *testing.T) {
	var tasks []string
	for name, change := range map[string]func(*module.Core){
		"erasure":  func(c *module.Core) { c.EraseVisitor = nil },
		"sign-ins": func(c *module.Core) { c.SignIns = nil },
	} {
		c := core(t, &tasks, demoMode)
		change(&c)
		if _, err := module.BuildAll([]module.Module{wire.Module()}, &module.Env{}, c); err == nil {
			t.Errorf("built without the %s", name)
		}
	}
}
