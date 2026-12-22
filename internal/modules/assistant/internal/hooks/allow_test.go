// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// sending is a call of tool that sends to ds, besides its own targets, as
// the rounds describe it: each destination is a target too.
func sending(tool string, targets []string, ds ...runs.Destination) runs.HookCall {
	hc := runs.HookCall{Tool: tool, Targets: targets, Destinations: ds, Writes: true, Confirmed: true}
	for _, d := range ds {
		hc.Targets = append(hc.Targets, d.Target())
	}
	return hc
}

func mailTo(to string) runs.Destination { return runs.Destination{Kind: "mail", Value: to} }

func host(name string) runs.Destination {
	return runs.Destination{Kind: runs.DestinationHost, Value: name}
}

// allowCase is a call an allow rule on the targets allowed passes or not.
type allowCase struct {
	allowed []string
	call    runs.HookCall
	pass    bool
}

func allowCases() map[string]allowCase {
	mailTool := []string{"tools/my_mail_send"}
	both := []string{
		"browser", "browser/docs.example", "browser/.docs.example", "browser/.example",
		"browser/evil.test", "browser/.evil.test", "browser/.test",
	}
	here, there := uuid.NewV7(), uuid.NewV7()
	in := func(targets ...string) runs.HookCall {
		return runs.HookCall{Tool: "schedule_task", Targets: append([]string{"tools/schedule_task"}, targets...), ChannelID: here}
	}
	form := runs.Destination{Kind: runs.DestinationForm, Value: "docs.example"}
	fetch := []string{"web/docs.example", "web/.docs.example", "web/.example"}
	return map[string]allowCase{
		"one recipient inside":  {[]string{"mail:@example.com"}, sending("my_mail_send", mailTool, mailTo("ann@example.com")), true},
		"one recipient outside": {[]string{"mail:@example.com"}, sending("my_mail_send", mailTool, mailTo("evil@attacker.test")), false},
		"one inside and one outside": {
			[]string{"mail:@example.com"}, sending("my_mail_send", mailTool, mailTo("ann@example.com"), mailTo("evil@attacker.test")), false,
		},
		"each by a pattern of its own": {
			[]string{"mail:@example.com", "mail:bob@partner.test"},
			sending("my_mail_send", mailTool, mailTo("ann@example.com"), mailTo("bob@partner.test")), true,
		},
		"the tool alone": {mailTool, sending("my_mail_send", mailTool, mailTo("ann@example.com"), mailTo("evil@attacker.test")), true},
		"the tool, but the recipients are named": {
			append([]string{"mail:@example.com"}, mailTool...), sending("my_mail_send", mailTool, mailTo("evil@attacker.test")), false,
		},
		"a thread whose people nobody named": {
			append([]string{"mail:@example.com"}, mailTool...), sending("my_mail_reply", mailTool, runs.Destination{Kind: "thread", Value: "t1"}), false,
		},
		"a mail with a file the rule says nothing about": {
			[]string{"mail:@example.com"}, sending("my_mail_send", mailTool, mailTo("ann@example.com"), runs.Destination{Kind: "file", Value: "f"}), false,
		},
		"a page of a host":        {[]string{"web/docs.example"}, sending("web_fetch", fetch, host("docs.example")), true},
		"a page under a domain":   {[]string{"web/.example"}, sending("web_fetch", fetch, host("docs.example")), true},
		"a host as a destination": {[]string{"host:**.example.com"}, sending("web_fetch", nil, host("docs.example.com")), true},
		"the search": {
			[]string{"web-search"}, sending("web_search", []string{"web-search"}, runs.Destination{Kind: runs.DestinationQuery, Value: "news"}), true,
		},
		"a browser to one of two": {[]string{"browser/docs.example"}, sending("use_browser", both, host("docs.example"), host("evil.test")), false},
		"a browser to both": {
			[]string{"browser/docs.example", "browser/.test"}, sending("use_browser", both, host("docs.example"), host("evil.test")), true,
		},
		"the browser to any": {[]string{"browser"}, sending("use_browser", both, host("docs.example"), host("evil.test")), true},
		"typing into an allowed host": {
			[]string{"browser/docs.example"}, sending("use_browser", both[:4], host("docs.example"), form), true,
		},
		"files of one folder": {
			[]string{"workspace/reports/*"}, runs.HookCall{Tool: "attach_file", Targets: []string{"workspace/reports/a", "workspace/reports/b"}}, true,
		},
		"a file outside the folder": {
			[]string{"workspace/reports/*"}, runs.HookCall{Tool: "attach_file", Targets: []string{"workspace/reports/a", "workspace/salaries"}}, false,
		},
		"a thread by its first message": {
			[]string{"messages/root"}, runs.HookCall{Tool: "read_thread", Targets: []string{"messages/reply", "messages/root"}}, true,
		},
		"in the channel":             {[]string{"channels/" + here.String()}, in("channels/" + here.String()), true},
		"from the channel elsewhere": {[]string{"channels/" + here.String()}, in("channels/"+here.String(), "channels/"+there.String()), false},
		"from elsewhere into it":     {[]string{"channels/" + there.String()}, in("channels/"+here.String(), "channels/"+there.String()), true},
		"any target":                 {nil, sending("my_mail_send", mailTool, mailTo("evil@attacker.test")), true},
		"everything by its pattern":  {[]string{"*"}, sending("my_mail_send", mailTool, mailTo("evil@attacker.test")), true},
	}
}

// An allow rule passes a call only when it names every place the call
// sends to; what names the call as a whole (its tool, its script) stands
// for the places the rule says nothing about.
func TestAnAllowRuleNamesEveryDestination(t *testing.T) {
	for name, tc := range allowCases() {
		h := hook(ScopeOrganization, name, ActionAllow, 0)
		h.Targets = tc.allowed
		if got := NewChain([]Hook{h}).Request(tc.call).Outcome; (got == runs.OutcomePass) != tc.pass {
			t.Errorf("%s: %s", name, got)
		}
	}
	// A deny rule still fails the call for any one place it names.
	deny := hook(ScopeOrganization, "never there", ActionDeny, 0)
	deny.Targets = []string{"mail:@attacker.test"}
	both := sending("my_mail_send", []string{"tools/my_mail_send"}, mailTo("ann@example.com"), mailTo("evil@attacker.test"))
	if got := NewChain([]Hook{deny}).Request(both); got.Outcome != runs.OutcomeDeny {
		t.Errorf("one denied recipient of two: %s", got.Outcome)
	}
}
