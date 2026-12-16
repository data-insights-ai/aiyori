// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

func trust(scope Scope, name string, level runs.Level) Hook {
	h := hook(scope, name, ActionTrust, 0)
	h.Trust.Level = level
	return h
}

func mail(addresses ...string) []runs.Destination {
	out := make([]runs.Destination, len(addresses))
	for i, a := range addresses {
		out[i] = runs.Destination{Kind: "mail", Value: a}
	}
	return out
}

// sendCall is my_mail_send after a tool result: tainted and outbound.
func sendCall(to ...string) runs.HookCall {
	c := runs.HookCall{Tool: "my_mail_send", Writes: true, Asks: true, Outbound: true, Tainted: true, Group: "mail", Destinations: mail(to...)}
	for _, d := range c.Destinations {
		c.Targets = append(c.Targets, d.Target())
	}
	return c
}

// A writing tool asks by default; a trust rule of the organization or the
// person lifts it, but not one in audit mode, nor one of another scope.
func TestATrustRuleLiftsAWritingTool(t *testing.T) {
	call := runs.HookCall{Tool: "calendar_create_event", Writes: true, Asks: true, Group: "calendar"}
	if v := NewChain(nil).Request(call); v.Outcome != runs.OutcomeConfirm || v.Ask.Reason != runs.AskDefault {
		t.Errorf("by default: %+v", v)
	}
	org := trust(ScopeOrganization, "calendar", runs.LevelTool)
	org.Tools = []string{"calendar_*"}
	v := NewChain([]Hook{org}).Request(call)
	if v.Outcome != runs.OutcomePass || v.Trust == nil || v.Trust.Hook != org.ID || v.Trust.Personal {
		t.Errorf("the organization's: %+v", v)
	}
	mine := trust(ScopePerson, "mine", runs.LevelTool)
	mine.Tools = []string{"calendar_create_event"}
	if v := NewChain([]Hook{mine}).Request(call); v.Outcome != runs.OutcomePass || !v.Trust.Personal {
		t.Errorf("the person's: %+v", v)
	}
	audited := mine
	audited.Mode = ModeAudit
	channel := mine
	channel.Scope = ScopeChannel
	for name, h := range map[string]Hook{"audit": audited, "channel": channel} {
		if v := NewChain([]Hook{h}).Request(call); v.Outcome != runs.OutcomeConfirm {
			t.Errorf("%s lifted it: %+v", name, v)
		}
	}
}

// Deny wins over every trust, and so does a confirm rule: a deny of the
// person's on a destination beats the organization's allowlist, and the
// organization's deny beats the person's blanket rule.
func TestDenyAndConfirmWinOverTrust(t *testing.T) {
	call := sendCall("eve@evil.example")
	allowlist := trust(ScopeOrganization, "allowlist", runs.LevelTarget)
	allowlist.Targets = []string{"mail:@evil.example"}
	deny := hook(ScopePerson, "never evil", ActionDeny, 0)
	deny.Targets = []string{"mail:@EVIL.example"}
	if v := NewChain([]Hook{allowlist, deny}).Request(call); v.Outcome != runs.OutcomeDeny || v.Hook != deny.ID {
		t.Errorf("a person's deny: %+v", v)
	}
	blanket := trust(ScopePerson, "all", runs.LevelAll)
	orgDeny := hook(ScopeOrganization, "no mail", ActionDeny, 0)
	orgDeny.Tools = []string{"my_mail_*"}
	if v := NewChain([]Hook{blanket, orgDeny}).Request(call); v.Outcome != runs.OutcomeDeny || v.Hook != orgDeny.ID {
		t.Errorf("the organization's deny: %+v", v)
	}
	confirm := hook(ScopeOrganization, "ask for mail", ActionConfirm, 0)
	confirm.Tools = []string{"my_mail_send"}
	if v := NewChain([]Hook{blanket, confirm}).Request(call); v.Outcome != runs.OutcomeConfirm || v.Ask.Reason != runs.AskRule {
		t.Errorf("a confirm rule: %+v", v)
	}
}

// A call that sends out after a tool result asks; a rule for its targets
// lifts it only when every destination matches, and needs no judge; a
// broad rule lifts it but sends a new destination to the judge.
func TestTargetRulesCoverEveryDestination(t *testing.T) {
	ann := trust(ScopePerson, "ann", runs.LevelTarget)
	ann.Targets = []string{"mail:ann@example.com"}
	c := NewChain([]Hook{ann})
	if v := c.Request(sendCall("ann@example.com")); v.Outcome != runs.OutcomePass || v.Trust.Judge {
		t.Errorf("ann: %+v", v)
	}
	if v := c.Request(sendCall("ann@example.com", "eve@evil.example")); v.Outcome != runs.OutcomeConfirm || v.Ask.Reason != runs.AskDefault {
		t.Errorf("ann and eve: %+v", v)
	}
	domain := trust(ScopeOrganization, "our domain", runs.LevelTarget)
	domain.Targets = []string{"mail:@example.org"}
	if v := NewChain([]Hook{ann, domain}).Request(sendCall("ann@example.com", "bob@example.org")); v.Outcome != runs.OutcomePass {
		t.Errorf("two rules together: %+v", v)
	}
	tool := trust(ScopePerson, "send", runs.LevelTool)
	tool.Tools = []string{"my_mail_send"}
	v := NewChain([]Hook{tool, ann}).Request(sendCall("ann@example.com"))
	if v.Outcome != runs.OutcomePass || v.Trust.Hook != ann.ID || v.Trust.Judge {
		t.Errorf("the target rule is the narrower: %+v", v)
	}
	v = NewChain([]Hook{tool}).Request(sendCall("eve@evil.example"))
	if v.Outcome != runs.OutcomePass || !v.Trust.Judge {
		t.Errorf("a new destination under a tool rule goes to the judge: %+v", v)
	}
	known := sendCall("eve@evil.example")
	known.Destinations[0].Known = true
	if v := NewChain([]Hook{tool}).Request(known); v.Trust == nil || v.Trust.Judge {
		t.Errorf("a known destination needs no judge: %+v", v)
	}
	untainted := sendCall("eve@evil.example")
	untainted.Tainted = false
	if v := NewChain([]Hook{tool}).Request(untainted); v.Trust == nil || v.Trust.Judge {
		t.Errorf("an untainted call needs no judge: %+v", v)
	}
	script := runs.HookCall{Tool: "run_skill_script", Writes: true, Outbound: true, Tainted: true, Group: runs.GroupSandbox}
	if v := NewChain([]Hook{trust(ScopePerson, "all", runs.LevelAll)}).Request(script); v.Trust == nil || !v.Trust.Judge {
		t.Errorf("a call without destinations goes to the judge: %+v", v)
	}
}

// A rule of the conversation holds there alone.
func TestAConversationRuleHoldsInItsConversation(t *testing.T) {
	here := uuid.NewV7()
	h := trust(ScopePerson, "here", runs.LevelConversation)
	h.Tools, h.Trust.ChannelID = []string{"web_fetch"}, here
	call := runs.HookCall{Tool: "web_fetch", Asks: true, Outbound: true, Group: runs.GroupWeb, ChannelID: here}
	if v := NewChain([]Hook{h}).Request(call); v.Outcome != runs.OutcomePass {
		t.Errorf("here: %+v", v)
	}
	call.ChannelID = uuid.NewV7()
	if v := NewChain([]Hook{h}).Request(call); v.Outcome != runs.OutcomeConfirm {
		t.Errorf("elsewhere: %+v", v)
	}
}

// Nothing lifts a guarded action but an organization rule that names it
// for the tool: not the person's rule for every tool, nor one of theirs
// that claims a guard.
func TestOnlyTheOrganizationLiftsAGuardedAction(t *testing.T) {
	call := runs.HookCall{Tool: "sheets_edit", Writes: true, Asks: true, Group: "documents", Guards: []string{"fetchingFormulas"}}
	blanket := trust(ScopePerson, "all", runs.LevelAll)
	v := NewChain([]Hook{blanket}).Request(call)
	if v.Outcome != runs.OutcomeConfirm || v.Ask.Reason != runs.AskGuard || v.Ask.Guard != "fetchingFormulas" || len(v.Ask.Levels) != 0 {
		t.Errorf("under the person's blanket: %+v", v)
	}
	claimed := blanket
	claimed.Trust.Guards, claimed.Tools = []string{"fetchingFormulas"}, []string{"sheets_edit"}
	if v := NewChain([]Hook{claimed}).Request(call); v.Outcome != runs.OutcomeConfirm {
		t.Errorf("a person's guard lifted it: %+v", v)
	}
	if err := (&Hook{Name: "x", Scope: ScopePerson, Action: ActionTrust, Tools: []string{"sheets_edit"},
		Trust: Trust{Level: runs.LevelTool, Guards: []string{"fetchingFormulas"}}}).check(); err == nil {
		t.Error("a person's rule took a guard")
	}
	org := trust(ScopeOrganization, "formulas", runs.LevelTool)
	org.Tools, org.Trust.Guards = []string{"sheets_edit"}, []string{"fetchingFormulas"}
	if v := NewChain([]Hook{org}).Request(call); v.Outcome != runs.OutcomePass {
		t.Errorf("the organization's: %+v", v)
	}
	// The organization lifts the guard; the person's rule then lifts the
	// question.
	guardOnly := org
	guardOnly.Tools = []string{"sheets_*"}
	guardOnly.Trust.Level = runs.LevelTarget
	guardOnly.Targets = []string{"file:none"}
	if v := NewChain([]Hook{guardOnly, blanket}).Request(call); v.Outcome != runs.OutcomePass || v.Trust.Hook != blanket.ID {
		t.Errorf("a lifted guard and the person's rule: %+v", v)
	}
	if v := NewChain([]Hook{guardOnly}).Request(call); v.Outcome != runs.OutcomeConfirm || v.Ask.Reason != runs.AskDefault {
		t.Errorf("a lifted guard alone: %+v", v)
	}
}

// The organization's caps hold over the person's rules, never over its
// own: the level per group, the blanket switch, internal mail only, the
// rules' lifetime and their end.
func TestTheOrganizationCapsThePersonsRules(t *testing.T) {
	now := time.Now()
	blanket := trust(ScopePerson, "all", runs.LevelAll)
	call := sendCall("eve@evil.example")
	caps := map[string]Policy{
		"mail capped at target": {MaxLevels: map[string]runs.Level{"mail": runs.LevelTarget}, Blanket: true},
		"no blanket":            {},
		"internal mail only":    {Blanket: true, InternalMailOnly: true, InternalDomains: []string{"example.org"}},
	}
	for name, p := range caps {
		if v := NewChain([]Hook{blanket}).Under(p, now).Request(call); v.Outcome != runs.OutcomeConfirm {
			t.Errorf("%s: %+v", name, v)
		}
	}
	org := trust(ScopeOrganization, "all", runs.LevelAll)
	if v := NewChain([]Hook{org}).Under(Policy{}, now).Request(call); v.Outcome != runs.OutcomePass {
		t.Errorf("the organization's own rule is not capped: %+v", v)
	}
	internal := sendCall("bob@example.org")
	if v := NewChain([]Hook{blanket}).Under(caps["internal mail only"], now).Request(internal); v.Outcome != runs.OutcomePass {
		t.Errorf("internal mail: %+v", v)
	}
	ended := blanket
	ended.Trust.ExpiresAt = new(now.Add(-time.Minute))
	old := blanket
	old.CreatedAt = now.AddDate(0, 0, -10)
	if v := NewChain([]Hook{ended}).Request(call); v.Outcome != runs.OutcomeConfirm {
		t.Errorf("an ended rule: %+v", v)
	}
	if v := NewChain([]Hook{old}).Under(Policy{Blanket: true, RuleDays: 7}, now).Request(call); v.Outcome != runs.OutcomeConfirm {
		t.Errorf("a rule past the lifetime: %+v", v)
	}
	levels := NewChain(nil).Under(caps["mail capped at target"], now).Levels(call)
	if !slices.Equal(levels, []runs.Level{runs.LevelTarget}) {
		t.Errorf("levels under a cap %v", levels)
	}
	call.ChannelID = uuid.NewV7()
	if got := NewChain(nil).Levels(call); !slices.Equal(got, runs.Levels) {
		t.Errorf("levels %v", got)
	}
	search := runs.HookCall{Tool: "web_search", Outbound: true, Tainted: true, Group: runs.GroupWeb, ChannelID: call.ChannelID,
		Destinations: []runs.Destination{{Kind: runs.DestinationQuery, Value: "q"}}}
	if got := NewChain(nil).Levels(search); slices.Contains(got, runs.LevelTarget) {
		t.Errorf("a search offers a rule for a target: %v", got)
	}
}

// A person's rule counts at most as many calls an hour as the
// organization allows; its own lower cap holds, a higher one does not.
// The organization's own rule keeps its cap.
func TestAPersonsRateCapNeverPassesTheOrganizations(t *testing.T) {
	now := time.Now()
	p := Policy{Blanket: true, CallsPerHour: 20, ExternalPerHour: 5}
	call := sendCall("bob@example.org")
	for name, c := range map[string]struct{ calls, external, wantCalls, wantExternal int }{
		"higher": {calls: 500, external: 500, wantCalls: 20, wantExternal: 5},
		"lower":  {calls: 3, external: 1, wantCalls: 3, wantExternal: 1},
		"unset":  {wantCalls: 20, wantExternal: 5},
	} {
		h := trust(ScopePerson, "all", runs.LevelAll)
		h.Trust.CallsPerHour, h.Trust.ExternalPerHour = c.calls, c.external
		v := NewChain([]Hook{h}).Under(p, now).Request(call)
		if v.Trust == nil || v.Trust.CallsPerHour != c.wantCalls || v.Trust.ExternalPerHour != c.wantExternal {
			t.Errorf("%s: %+v", name, v.Trust)
		}
	}
	org := trust(ScopeOrganization, "all", runs.LevelAll)
	org.Trust.CallsPerHour = 500
	if v := NewChain([]Hook{org}).Under(p, now).Request(call); v.Trust == nil || v.Trust.CallsPerHour != 500 {
		t.Errorf("the organization's: %+v", v.Trust)
	}
}

// A tool without a group is capped at the lowest level the organization
// set for any group, so it escapes no cap; one with a group at its own.
func TestAToolWithoutAGroupGetsTheLowestCap(t *testing.T) {
	p := Policy{MaxLevels: map[string]runs.Level{"mail": runs.LevelTarget, "web": runs.LevelAsk}, Blanket: true}
	if got := p.Cap(""); got != runs.LevelAsk {
		t.Errorf("no group: %s", got)
	}
	if got := p.Cap("calendar"); got != runs.LevelAll {
		t.Errorf("a group without a cap: %s", got)
	}
	call := runs.HookCall{Tool: "odd_tool", Writes: true, Asks: true}
	if v := NewChain([]Hook{trust(ScopePerson, "all", runs.LevelAll)}).Under(p, time.Now()).Request(call); v.Outcome != runs.OutcomeConfirm {
		t.Errorf("a person's rule lifted an ungrouped tool: %+v", v)
	}
}

// A run nobody waits on uses only rules for targets marked unattended,
// and a person's only while the organization allows it.
func TestUnattendedRunsUseOnlyMarkedTargetRules(t *testing.T) {
	call := sendCall("ann@example.com")
	call.Unattended = true
	blanket := trust(ScopePerson, "all", runs.LevelAll)
	marked := trust(ScopePerson, "ann", runs.LevelTarget)
	marked.Targets, marked.Trust.Unattended = []string{"mail:ann@example.com"}, true
	unmarked := marked
	unmarked.Trust.Unattended = false
	allowed := Policy{Blanket: true, Unattended: true}
	for name, h := range map[string]Hook{"blanket": blanket, "unmarked": unmarked} {
		if v := NewChain([]Hook{h}).Under(allowed, time.Now()).Request(call); v.Outcome != runs.OutcomeConfirm {
			t.Errorf("%s: %+v", name, v)
		}
	}
	if v := NewChain([]Hook{marked}).Under(allowed, time.Now()).Request(call); v.Outcome != runs.OutcomePass {
		t.Errorf("marked: %+v", v)
	}
	if v := NewChain([]Hook{marked}).Under(Policy{Blanket: true}, time.Now()).Request(call); v.Outcome != runs.OutcomeConfirm {
		t.Errorf("marked, the organization does not allow it: %+v", v)
	}
}

// In a run nobody waits on, every destination needs a rule that holds
// there: a rule not marked unattended, or the person's while the
// organization does not allow it, vouches for none, even beside a marked
// rule for another destination. A run someone waits on keeps both.
func TestUnattendedRunsNeedAHoldingRuleForEveryDestination(t *testing.T) {
	now := time.Now()
	ann := trust(ScopePerson, "ann", runs.LevelTarget)
	ann.Targets, ann.Trust.Unattended = []string{"mail:ann@example.com"}, true
	bob := trust(ScopePerson, "bob", runs.LevelTarget)
	bob.Targets = []string{"mail:bob@example.com"}
	orgAnn := ann
	orgAnn.Scope = ScopeOrganization
	markedBob := bob
	markedBob.Trust.Unattended = true
	for name, c := range map[string]struct {
		hooks  []Hook
		policy Policy
	}{
		"the person's unmarked rule":                 {[]Hook{ann, bob}, Policy{Blanket: true, Unattended: true}},
		"the person's rule, unattended switched off": {[]Hook{orgAnn, markedBob}, Policy{Blanket: true}},
	} {
		call := sendCall("ann@example.com", "bob@example.com")
		call.Unattended = true
		v := NewChain(c.hooks).Under(c.policy, now).Request(call)
		if v.Outcome != runs.OutcomeConfirm || v.Trust != nil {
			t.Errorf("%s lifted it: %+v", name, v)
		}
		call.Unattended = false
		v = NewChain(c.hooks).Under(c.policy, now).Request(call)
		if v.Outcome != runs.OutcomePass {
			t.Errorf("%s, someone waits: %+v", name, v)
		}
	}
}

func TestDestinationPatterns(t *testing.T) {
	for p, cases := range map[string]map[string]bool{
		"mail:@example.com":      {"mail:ann@Example.com": true, "mail:ann@sub.example.com": false, "host:example.com": false},
		"mail:ann@example.com":   {"mail:ANN@example.com": true, "mail:bob@example.com": false},
		"host:example.com":       {"host:example.com": true, "host:www.example.com": false},
		"host:*.example.com":     {"host:www.example.com": true, "host:a.b.example.com": false, "host:example.com": false},
		"host:**.example.com":    {"host:example.com": true, "host:a.b.example.com": true, "host:badexample.com": false},
		"folder:1AbC":            {"folder:1AbC": true, "folder:1abc": false},
		"messages/root":          {"messages/root": true},
		"connectors/drive/list*": {"connectors/drive/list_files": true},
	} {
		for value, want := range cases {
			if got := matchOne(p, value); got != want {
				t.Errorf("%s ~ %s = %v", p, value, got)
			}
		}
	}
	for _, bad := range []string{"mail:@", "mail:a*@x.com", "host:*", "host:localhost", "folder:a/b", "phone:1"} {
		if DestinationPattern(bad) {
			t.Errorf("%s is a destination pattern", bad)
		}
	}
}

func TestATrustRuleIsCheckedWhenItIsMade(t *testing.T) {
	for name, h := range map[string]Hook{
		"no level":                 {Name: "x", Scope: ScopePerson, Action: ActionTrust, Tools: []string{"a"}},
		"of a channel":             {Name: "x", Scope: ScopeChannel, Action: ActionTrust, Tools: []string{"a"}, Trust: Trust{Level: runs.LevelTool}},
		"tool without tools":       {Name: "x", Scope: ScopePerson, Action: ActionTrust, Trust: Trust{Level: runs.LevelTool}},
		"tool for a bare *":        {Name: "x", Scope: ScopePerson, Action: ActionTrust, Tools: []string{"*"}, Trust: Trust{Level: runs.LevelTool}},
		"target without targets":   {Name: "x", Scope: ScopePerson, Action: ActionTrust, Trust: Trust{Level: runs.LevelTarget}},
		"target of no destination": {Name: "x", Scope: ScopePerson, Action: ActionTrust, Targets: []string{"messages/1"}, Trust: Trust{Level: runs.LevelTarget}},
		"conversation without it":  {Name: "x", Scope: ScopePerson, Action: ActionTrust, Tools: []string{"a"}, Trust: Trust{Level: runs.LevelConversation}},
		"all with tools":           {Name: "x", Scope: ScopePerson, Action: ActionTrust, Tools: []string{"a"}, Trust: Trust{Level: runs.LevelAll}},
		"unattended tool": {
			Name: "x", Scope: ScopePerson, Action: ActionTrust, Tools: []string{"a"}, Trust: Trust{Level: runs.LevelTool, Unattended: true},
		},
		"a deny with a level": {Name: "x", Scope: ScopePerson, Action: ActionDeny, Trust: Trust{Level: runs.LevelTool}},
		"rate cap too high":   {Name: "x", Scope: ScopePerson, Action: ActionTrust, Trust: Trust{Level: runs.LevelAll, CallsPerHour: 5000}},
	} {
		if err := h.check(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	ok := Hook{
		Name: "x", Scope: ScopePerson, Action: ActionTrust, Targets: []string{"host:**.example.com"},
		Trust: Trust{Level: runs.LevelTarget, Unattended: true},
	}
	if err := ok.check(); err != nil {
		t.Error(err)
	}
}
