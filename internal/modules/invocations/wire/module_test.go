// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/wire"
)

// The module cannot be switched off, has its schema and declares its
// personal data with a retention; it builds without
// AGENT_INVOCATION_RETENTION on the core's run retention, and not
// without either.
func TestTheModuleIsAlwaysOnWithItsPersonalData(t *testing.T) {
	m := wire.Module()
	p, err := m.Configure(&module.Env{})(moduletest.Core(t))
	if err != nil || !m.AlwaysOn || m.Schema == nil || !p.Personal.Keeps() || p.Personal.Retain == nil {
		t.Fatalf("module %+v provides %+v, %v", m, p, err)
	}
	// identity shows the runtime the module derives (ADR 0040).
	if p.Ports.Invocations == nil || p.Ports.Runtimes == nil {
		t.Errorf("ports %+v", p.Ports)
	}
	core := moduletest.Core(t)
	core.RunRetention = 0
	_, err = m.Configure(&module.Env{})(core)
	if err == nil {
		t.Error("built without a retention")
	}
	t.Setenv("AGENT_INVOCATION_RETENTION", "720h")
	env := &module.Env{}
	_, err = m.Configure(env)(core)
	if err != nil || env.Err() != nil {
		t.Errorf("with its own retention: %v, %v", err, env.Err())
	}
}

// The admins read the caps as the operator set them.
func TestTheSettingsNameTheConfiguredCaps(t *testing.T) {
	t.Setenv("AGENT_INVOCATIONS_PER_ASKER_PER_HOUR", "5")
	m := wire.On(func(module.Core) invocations.Store { return invocationstest.NewStore() })
	p, err := m.Configure(&module.Env{})(moduletest.Core(t))
	if err != nil {
		t.Fatal(err)
	}
	ops := p.API.(api.InvocationsPart)
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember, SessionID: uuid.NewV7()})
	got, err := ops.GetAgentSettings(ctx, api.GetAgentSettingsRequestObject{})
	if err != nil || got != (api.GetAgentSettings200JSONResponse{InvocationsPerAskerPerHour: 5, InvocationsPerChannelPerHour: 60}) {
		t.Errorf("settings %+v, %v", got, err)
	}
}

// A retention that is no duration stops the start.
func TestABadRetentionFails(t *testing.T) {
	t.Setenv("AGENT_INVOCATION_RETENTION", "ten years")
	env := &module.Env{}
	wire.Module().Configure(env)
	if env.Err() == nil {
		t.Error("accepted")
	}
}

// The caps are the module's keyed limiters, sized by their settings; a
// bad one stops the start, and a core whose api registered no such
// limiter refuses the build.
func TestTheCapsAreTheModulesLimiters(t *testing.T) {
	m := wire.Module()
	names := map[string]int{}
	for _, l := range m.Limits {
		names[l.Name] = l.Count
	}
	if names["agent-invocations-per-asker"] != 30 || names["agent-invocations-per-channel"] != 60 {
		t.Errorf("limits %+v", m.Limits)
	}
	t.Setenv("AGENT_INVOCATIONS_PER_ASKER_PER_HOUR", "many")
	env := &module.Env{}
	m.Configure(env)
	if env.Err() == nil {
		t.Error("a bad cap is accepted")
	}
	core := moduletest.Core(t)
	core.Limiter = func(string) module.Limiter { return nil }
	_, err := wire.Module().Configure(&module.Env{})(core)
	if err == nil {
		t.Error("built without its limiters")
	}
}

// refusing is a limiter whose cap is reached.
type refusing struct{ asked *[]string }

func (r refusing) Allow(_ context.Context, key string) (bool, time.Duration, error) {
	*r.asked = append(*r.asked, key)
	return false, time.Minute, nil
}

// The work role counts a wake of an agent that is no member against the
// caps, in the limiters the api counts in: past them its answer closes
// refused, and a work role whose core lacks them does not build.
func TestTheWorkRoleCapsAWakeOfAnAgentThatIsNoMember(t *testing.T) {
	var asked []string
	core := moduletest.Core(t)
	core.Limiter = func(name string) module.Limiter {
		if name == "agent-invocations-per-asker" || name == "agent-invocations-per-channel" {
			return refusing{&asked}
		}
		return nil
	}
	m := wire.On(func(module.Core) invocations.Store { return invocationstest.NewStore() })
	w, err := m.Work(&module.Env{})(core)
	if err != nil {
		t.Fatal(err)
	}
	svc, ok := w.Offers.(*invocations.Service)
	if !ok || w.Ports.Invocations == nil {
		t.Fatalf("the work offers %T, ports %+v", w.Offers, w.Ports)
	}
	wake := invocations.Ask{
		Runtime: invocations.RuntimeHosted, Kind: invocations.KindDirect, AskerMember: true,
		AskerReads: invocations.Grant{Reach: invocations.ReachConversation},
		Trigger:    invocations.TriggerMention, AskerID: uuid.NewV7(), ChannelID: uuid.NewV7(),
	}
	got, err := svc.Admit(t.Context(), wake)
	if err != nil || got.Refused != invocations.RefusedCapped || len(asked) == 0 {
		t.Errorf("a wake past the caps: %+v, %v (limiters asked %v)", got, err, asked)
	}
	core.Limiter = func(string) module.Limiter { return nil }
	_, err = m.Work(&module.Env{})(core)
	if err == nil {
		t.Error("the work role built without the caps' limiters")
	}
}
