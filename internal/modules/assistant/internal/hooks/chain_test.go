// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks

import (
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

func hook(scope Scope, name string, action Action, priority int) Hook {
	return Hook{ID: uuid.NewV7(), Scope: scope, Name: name, Action: action, Priority: priority, Mode: ModeActive, CreatedAt: time.Now()}
}

func TestMutatorsRunByScopeThenPriorityThenName(t *testing.T) {
	org := hook(ScopeOrganization, "z-org", ActionRedact, 10)
	org.Pattern = "secret"
	later := hook(ScopeAssistant, "a-assistant", ActionRedact, -10)
	later.Pattern = `\[redacted\], \[redacted\]`
	chan1 := hook(ScopeChannel, "b", ActionRedact, 5)
	chan1.Pattern = "b-word"
	chan2 := hook(ScopeChannel, "a", ActionRedact, 5)
	chan2.Pattern = "a-word"
	first := hook(ScopeChannel, "z", ActionRedact, -5)
	first.Pattern = "z-word"
	c := NewChain([]Hook{later, chan1, org, chan2, first})
	var names []string
	for _, h := range c.hooks {
		names = append(names, h.Name)
	}
	if got := strings.Join(names, " "); got != "z-org z a b a-assistant" {
		t.Errorf("order %q", got)
	}
	// The assistant's redaction matches only what the organization's and
	// the channel's left: each mutator takes what the one before returned.
	out, applied := one(c.Response(runs.HookCall{Tool: "read_thread"}, []string{"a secret, a-word"}))
	if out != "a [redacted]" {
		t.Errorf("result %q", out)
	}
	if len(applied) != 3 || applied[0].HookID != org.ID || applied[2].HookID != later.ID {
		t.Errorf("applied %+v", applied)
	}
}

func TestADenialHoldsWhateverAnotherScopeAllows(t *testing.T) {
	deny := hook(ScopeOrganization, "no reactions", ActionDeny, 0)
	deny.Tools = []string{"react"}
	allow := hook(ScopeAssistant, "react only", ActionAllow, 0)
	allow.Tools = []string{"react"}
	c := NewChain([]Hook{allow, deny})
	v := c.Request(runs.HookCall{Tool: "react", Targets: []string{"messages/1"}})
	if v.Outcome != runs.OutcomeDeny || v.Hook != deny.ID {
		t.Errorf("verdict %+v", v)
	}
	if c.Offers("react") || c.Offers("read_thread") {
		t.Error("a denied tool and one the allow leaves out are offered")
	}
	// The allow fails what it does not name.
	if v := c.Request(runs.HookCall{Tool: "read_thread"}); v.Outcome != runs.OutcomeDeny || v.Hook != allow.ID {
		t.Errorf("verdict %+v", v)
	}
}

func TestAConfirmAsksUntilTheCallIsConfirmed(t *testing.T) {
	confirm := hook(ScopeChannel, "ask first", ActionConfirm, 0)
	confirm.Tools = []string{"rea*", "pay"}
	c := NewChain([]Hook{confirm})
	if v := c.Request(runs.HookCall{Tool: "react"}); v.Outcome != runs.OutcomeConfirm || v.Hook != confirm.ID {
		t.Errorf("verdict %+v", v)
	}
	v := c.Request(runs.HookCall{Tool: "react", Confirmed: true})
	if v.Outcome != runs.OutcomePass || len(v.Applied) != 1 || v.Applied[0].Decision != decisionConfirmed {
		t.Errorf("confirmed %+v", v)
	}
	if v := c.Request(runs.HookCall{Tool: "pin_message"}); v.Outcome != runs.OutcomePass || len(v.Applied) != 0 {
		t.Errorf("another tool %+v", v)
	}
	// A deny decides over a confirm: nobody is asked about a call that
	// cannot run.
	deny := hook(ScopeAssistant, "never", ActionDeny, 0)
	if v := NewChain([]Hook{confirm, deny}).Request(runs.HookCall{Tool: "react"}); v.Outcome != runs.OutcomeDeny {
		t.Errorf("deny and confirm %+v", v)
	}
}

func TestAnAuditHookOnlyRecords(t *testing.T) {
	deny := hook(ScopeOrganization, "watch", ActionDeny, 0)
	deny.Mode = ModeAudit
	limit := hook(ScopeOrganization, "short", ActionCap, 0)
	limit.Mode, limit.MaxChars = ModeAudit, 100
	c := NewChain([]Hook{deny, limit})
	if v := c.Request(runs.HookCall{Tool: "react"}); v.Outcome != runs.OutcomePass || v.Applied[0].Decision != "audit:denied" {
		t.Errorf("verdict %+v", v)
	}
	long := strings.Repeat("x", 150)
	if out, applied := one(c.Response(runs.HookCall{Tool: "react"}, []string{long})); out != long || applied[0].Decision != "audit:capped" {
		t.Errorf("result %d %+v", len(out), applied)
	}
	if !c.Offers("react") {
		t.Error("an audit hook hides a tool")
	}
}

func TestACapCutsAndTargetsNarrowAHook(t *testing.T) {
	limit := hook(ScopeOrganization, "short", ActionCap, 0)
	limit.MaxChars, limit.Targets = 100, []string{"messages/a*"}
	c := NewChain([]Hook{limit})
	long := strings.Repeat("é", 150)
	out, _ := one(c.Response(runs.HookCall{Tool: "read_thread", Targets: []string{"messages/abc"}}, []string{long}))
	if out != strings.Repeat("é", 100)+" [cut]" {
		t.Errorf("cut %q", out)
	}
	if out, _ := one(c.Response(runs.HookCall{Tool: "read_thread", Targets: []string{"messages/b"}}, []string{long})); out != long {
		t.Error("a hook of another target cut")
	}
	// A hook with targets never hides a tool: it holds for some calls only.
	deny := hook(ScopeOrganization, "not there", ActionDeny, 0)
	deny.Targets = []string{"messages/a*"}
	if !NewChain([]Hook{deny}).Offers("react") {
		t.Error("a targeted deny hides the tool")
	}
}

func TestAHookIsCheckedWhenItIsMade(t *testing.T) {
	for name, h := range map[string]Hook{
		"no name":            {Action: ActionDeny},
		"unknown action":     {Name: "x", Action: "pay"},
		"redact without":     {Name: "x", Action: ActionRedact},
		"bad expression":     {Name: "x", Action: ActionRedact, Pattern: "("},
		"cap too small":      {Name: "x", Action: ActionCap, MaxChars: 10},
		"deny with pattern":  {Name: "x", Action: ActionDeny, Pattern: "a"},
		"tool with a space":  {Name: "x", Action: ActionDeny, Tools: []string{"re act"}},
		"priority too large": {Name: "x", Action: ActionDeny, Priority: 5000},
		"unknown mode":       {Name: "x", Action: ActionDeny, Mode: "loud"},
	} {
		if err := h.check(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	ok := Hook{Name: " IBAN ", Action: ActionRedact, Pattern: `[A-Z]{2}\d{2}[A-Z0-9]{11,30}`, Tools: []string{"read_*"}}
	if err := ok.check(); err != nil || ok.Name != "IBAN" || ok.Mode != ModeActive {
		t.Errorf("%+v: %v", ok, err)
	}
	if ok.Type() != "mutation" || ok.Phase() != "response" || (Hook{Action: ActionConfirm}).Phase() != "request" {
		t.Error("type or phase")
	}
}

func one(texts []string, applied []runs.Applied) (string, []runs.Applied) {
	return strings.Join(texts, "|"), applied
}

// A pattern matches a message's text as written, across its lines, not
// the encoded result, where a newline is \n; a cut counts every text.
func TestRedactionAndCutsWorkOnTheTexts(t *testing.T) {
	iban := hook(ScopeOrganization, "iban", ActionRedact, 0)
	iban.Pattern = `DE\d{2}\s+\d{4}`
	c := NewChain([]Hook{iban})
	out, applied := c.Response(runs.HookCall{Tool: "read_thread"}, []string{"pay DE89\n3704 now", "none"})
	if !slices.Equal(out, []string{"pay [redacted] now", "none"}) || len(applied) != 1 {
		t.Errorf("redacted %q %+v", out, applied)
	}
	limit := hook(ScopeOrganization, "short", ActionCap, 0)
	limit.MaxChars = 5
	out, _ = NewChain([]Hook{limit}).Response(runs.HookCall{Tool: "read_thread"}, []string{"abc", "defgh", "ijk"})
	if !slices.Equal(out, []string{"abc", "de [cut]", ""}) {
		t.Errorf("cut %q", out)
	}
}

// A rule on a thread's first message holds for a call that names a reply
// and carries the thread's first message as a target too.
func TestARuleOnARootCoversItsThread(t *testing.T) {
	deny := hook(ScopeChannel, "not that thread", ActionDeny, 0)
	deny.Targets = []string{"messages/root"}
	c := NewChain([]Hook{deny})
	if v := c.Request(runs.HookCall{Tool: "read_thread", Targets: []string{"messages/reply", "messages/root"}}); v.Outcome != runs.OutcomeDeny {
		t.Errorf("verdict %+v", v)
	}
	if v := c.Request(runs.HookCall{Tool: "read_thread", Targets: []string{"messages/other"}}); v.Outcome != runs.OutcomePass {
		t.Errorf("another thread: %+v", v)
	}
}
