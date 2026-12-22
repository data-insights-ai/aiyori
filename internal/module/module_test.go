// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module_test

import (
	"context"
	"errors"
	"go/token"
	"reflect"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

func built(name string, schema *module.Schema, p module.Provides) module.Module {
	return module.Module{Name: name, Schema: schema, Configure: func(*module.Env) module.Build {
		return func(module.Core) (module.Provides, error) { return p, nil }
	}}
}

var erase = module.Personal{
	Erase:  func(context.Context, module.Erasure) error { return nil },
	Export: func(context.Context, uuid.UUID) (func(module.ExportWriter), error) { return nil, nil },
}

// Every module says what it keeps of a person, None or Export and Erase
// but never both, a name is listed once and an endpoint can be served; every problem is reported together.
func TestBuildAllRefusesWhatTheCoreCannotRelyOn(t *testing.T) {
	schema := &module.Schema{}
	keepsNothing := module.Provides{Personal: module.Personal{None: "keeps nothing"}}
	_, err := module.BuildAll([]module.Module{built("a", schema, module.Provides{Personal: erase}), built("b", nil, keepsNothing)}, &module.Env{}, module.Core{})
	if err != nil {
		t.Fatal(err)
	}
	keepsNoData := module.Provides{Personal: module.Personal{None: "keeps no person's data"}}
	_, err = module.BuildAll([]module.Module{built("a", nil, keepsNoData)}, &module.Env{}, module.Core{})
	if err != nil {
		t.Fatal(err)
	}
	none := module.Personal{None: "keeps nothing"}
	both := erase
	both.None = "keeps nothing"
	half := module.Personal{Erase: erase.Erase}
	_, err = module.BuildAll([]module.Module{
		built("a", schema, module.Provides{Personal: none}), built("a", nil, module.Provides{Personal: none, Jobs: []module.Jobs{{Queue: "q"}}}),
		built("c", nil, module.Provides{}), built("d", nil, module.Provides{Personal: both}), built("e", nil, module.Provides{Personal: half}),
		built("f", nil, module.Provides{Personal: none, Endpoint: &module.Endpoint{Name: "the f endpoint"}}),
	}, &module.Env{}, module.Core{})
	for _, want := range []string{
		"listed twice", `queue "q"`, "module c: declares no personal data", "module d: Personal.None",
		"module e: declares no personal data", "module f: its endpoint needs",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want %q", err, want)
		}
	}
}

// Bad settings stop the start before anything is built.
func TestBadSettingsStopTheBuild(t *testing.T) {
	t.Setenv("MODULE_TEST_COUNT", "-3")
	builds := 0
	m := module.Module{Name: "a", Configure: func(env *module.Env) module.Build {
		env.PositiveInt("MODULE_TEST_COUNT", 1)
		return func(module.Core) (module.Provides, error) { builds++; return module.Provides{}, nil }
	}}
	if _, err := module.BuildAll([]module.Module{m}, &module.Env{}, module.Core{}); err == nil || builds != 0 {
		t.Errorf("%v, %d builds", err, builds)
	}
	var env module.Env
	if n := env.PositiveInt("MODULE_TEST_UNSET", 7); n != 7 || env.Err() != nil {
		t.Errorf("%d, %v", n, env.Err())
	}
}

func TestTheExportsItemsStopAtTheFirstError(t *testing.T) {
	broken := errors.New("broken")
	seq := func(yield func(int, error) bool) {
		if yield(1, nil) {
			yield(0, broken)
		}
	}
	var got []any
	var errs []error
	for v, err := range module.Each(seq, func(n int) int { return n * 2 }) {
		got, errs = append(got, v), append(errs, err)
	}
	if !slices.Equal(got, []any{2, nil}) || !errors.Is(errs[1], broken) {
		t.Errorf("%v %v", got, errs)
	}
	var all []any
	for v, err := range module.All([]string{"a", "b"}, strings.ToUpper) {
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, v)
	}
	if !slices.Equal(all, []any{"A", "B"}) {
		t.Error(all)
	}
}

// Every field of Ports is an exported interface of a core package, so the
// compiler checks a module's implementation and the core never imports
// the module (ADR 0018, rule "typed").
func TestEveryCorePortIsAnExportedInterfaceOfTheCore(t *testing.T) {
	for f := range reflect.TypeFor[module.Ports]().Fields() {
		ty := f.Type
		if !f.IsExported() || ty.Kind() != reflect.Interface || !token.IsExported(ty.Name()) ||
			!strings.HasPrefix(ty.PkgPath(), "github.com/data-insights-ai/aiyori/internal/") ||
			strings.Contains(ty.PkgPath(), "/internal/modules/") || strings.HasSuffix(ty.PkgPath(), "/internal/module") {
			t.Errorf("Ports.%s is %s of %q: want an exported interface of a core package", f.Name, ty, ty.PkgPath())
		}
	}
}

// A module hears only what a core package emits with one canonical copy:
// identity's session.ended, never a fan-out like chat's channels.changed
// nor a name no core lists.
func TestBuildAllRefusesAnEventNoCoreEmits(t *testing.T) {
	none := module.Personal{None: "keeps nothing"}
	hearing := func(name module.CoreEvent) []module.Module {
		hear := func(context.Context, []byte) error { return nil }
		return []module.Module{built("a", nil, module.Provides{Personal: none, Hears: map[module.CoreEvent]module.Hear{name: hear}})}
	}
	if _, err := module.BuildAll(hearing(module.CoreEvent(identity.SessionEnded)), &module.Env{}, module.Core{}); err != nil {
		t.Errorf("session.ended: %v", err)
	}
	for _, name := range []module.CoreEvent{module.CoreEvent(chat.ChannelsChanged), "session.endde"} {
		if _, err := module.BuildAll(hearing(name), &module.Env{}, module.Core{}); err == nil || !strings.Contains(err.Error(), string(name)) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if kind := module.CoreEvents()[module.CoreEvent(chat.MemberAdded)]; kind != "channel" {
		t.Errorf("member.added is heard on %q, want its channel's copy", kind)
	}
	// A module's own event is heard once it emits it, by any module; it
	// never emits a core's.
	own := hearing("group.member_added")
	own = append(own, built("b", nil, module.Provides{Personal: none, Emits: map[module.CoreEvent]string{"group.member_added": "user"}}))
	out, err := module.BuildAll(own, &module.Env{}, module.Core{})
	if err != nil || module.Heard(out)["group.member_added"] != "user" {
		t.Errorf("a module's own event: %v", err)
	}
	coreEvent := map[module.CoreEvent]string{module.CoreEvent(identity.SessionEnded): "user"}
	stolen := []module.Module{built("c", nil, module.Provides{Personal: none, Emits: coreEvent})}
	if _, err := module.BuildAll(stolen, &module.Env{}, module.Core{}); err == nil {
		t.Error("a module emitted a core event")
	}
}

// A module that needs another is built after it, whatever the list's
// order, and gets its offer; the built list keeps the list's order. A
// need that is not listed, or a cycle, refuses the build.
func TestBuildAllBuildsWhatAModuleNeedsFirst(t *testing.T) {
	none := module.Provides{Personal: module.Personal{None: "nothing"}}
	var got any
	caller := module.Module{Name: "caller", Needs: []string{"callee"}, Configure: func(*module.Env) module.Build {
		return func(c module.Core) (module.Provides, error) { got = c.Needed["callee"]; return none, nil }
	}}
	offering := none
	offering.Offers = "service"
	b, err := module.BuildAll([]module.Module{caller, built("callee", nil, offering)}, &module.Env{}, module.Core{})
	if err != nil || got != "service" || len(b) != 2 || b[0].Name != "caller" {
		t.Errorf("needed %v, built %d, %v", got, len(b), err)
	}
	if _, err := module.BuildAll([]module.Module{caller}, &module.Env{}, module.Core{}); err == nil || !strings.Contains(err.Error(), "needs module callee") {
		t.Errorf("a need not listed: %v", err)
	}
	loop := built("callee", nil, none)
	loop.Needs = []string{"caller"}
	if _, err := module.BuildAll([]module.Module{caller, loop}, &module.Env{}, module.Core{}); err == nil {
		t.Error("a cycle of needs was built")
	}
}

// WithNeeds keeps a module and what it needs, through their needs, in the
// list's order.
func TestWithNeedsKeepsAModuleAndWhatItNeeds(t *testing.T) {
	list := []module.Module{{Name: "a", Needs: []string{"b"}}, {Name: "b"}, {Name: "c", Needs: []string{"a"}}, {Name: "d"}}
	var got []string
	for _, m := range module.WithNeeds(list, "c") {
		got = append(got, m.Name)
	}
	if strings.Join(got, ",") != "a,b,c" {
		t.Errorf("modules %v", got)
	}
}
