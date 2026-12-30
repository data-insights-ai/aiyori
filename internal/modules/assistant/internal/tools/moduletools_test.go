// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// fakeModuleTools offers a calendar tool and records whom each call was for.
type fakeModuleTools struct {
	called  []module.AssistantToolContext
	problem string
}

func (*fakeModuleTools) Tools(context.Context, module.AssistantToolContext) (module.ToolOffer, error) {
	return module.ToolOffer{Tools: []module.AssistantTool{
		{Name: "calendar_free_busy", Needs: identity.ScopeCalendarRead, Group: module.ToolGroupCalendar},
		{Name: "my_mail_send", Needs: identity.ScopeMyMailWrite, Group: module.ToolGroupMail, Writes: true, Sends: true},
		{
			Name: "sheets_edit", Needs: identity.ScopeDocumentsWrite, Group: module.ToolGroupDocuments, Writes: true, Sends: true,
			GuardWhen:    map[string]module.Guard{"formulas": module.GuardFormulas},
			Destinations: []module.ToolDestination{{Input: "fileId", Kind: module.DestinationFile, Format: acmeFile}},
		},
	}}, nil
}

type toolProblem string

func (p toolProblem) Error() string       { return string(p) }
func (p toolProblem) ToolProblem() string { return string(p) }

func (f *fakeModuleTools) Call(_ context.Context, at module.AssistantToolContext, _ string, _ jsontext.Value, _ uuid.UUID) (module.ToolResult, error) {
	f.called = append(f.called, at)
	if f.problem != "" {
		return module.ToolResult{}, toolProblem(f.problem)
	}
	return module.ToolResult{Text: `{"busy":[]}`}, nil
}

// refuses is a chain whose rules refuse one tool.
type refuses struct {
	runs.Chain
	tool string
}

func (r refuses) Offers(name string) bool { return name != r.tool }

// A module's tool the api lists is offered, not where a rule refuses it
// nor to a key without its scope, and a reading one waits for no
// confirmation (the api holds a shared answer instead). It acts for the
// run's person whatever the input names; a module's refusal is what the
// model reads.
func TestModuleToolsActForTheRunsPerson(t *testing.T) {
	t.Parallel()
	mt := &fakeModuleTools{}
	run := ToolRun{AssistantID: uuid.NewV7(), RequestedBy: uuid.NewV7(), ChannelID: uuid.NewV7()}
	offered := map[string]Tool{}
	run.Chain, run.Tools = offersAll{}, offered
	added, err := WithModuleTools(t.Context(), mt, run)
	if _, ok := offered["calendar_free_busy"]; !ok || err != nil || len(offered) != 3 || len(added.Tools) != 3 || offered["calendar_free_busy"].Confirm {
		t.Fatalf("offered %v as %v: %v", offered, added, err)
	}
	// A writing tool asks the person unless a trust rule lifts it; one that
	// sends asks after any tool result too.
	if s := offered["my_mail_send"]; !s.Writes || !s.ConfirmByDefault || !s.ConfirmAfterResult || s.Confirm || offered["calendar_free_busy"].ConfirmByDefault {
		t.Errorf("the writing tool %+v", s)
	}
	// A spreadsheet's formulas, which fetch URLs, are a guarded action; its
	// values alone ask as any writing tool does. Each names its file.
	sheets := offered["sheets_edit"]
	args, err := sheets.Prepare(t.Context(), &runs.ToolCall{Input: map[string]any{"fileId": "s", "formulas": true}})
	if err != nil || !slices.Equal(args.Guards, []string{"fetchingFormulas"}) || len(args.Destinations) != 1 || args.Destinations[0].Target() != "file:s" {
		t.Errorf("formulas %+v %v", args, err)
	}
	args, err = sheets.Prepare(t.Context(), &runs.ToolCall{Input: map[string]any{"fileId": "s"}})
	if err != nil || len(args.Guards) != 0 || !sheets.ConfirmAfterResult {
		t.Errorf("values alone %+v %v", args, err)
	}
	refused := run
	refused.Chain, refused.Tools = refuses{tool: "calendar_free_busy"}, map[string]Tool{}
	some, _ := WithModuleTools(t.Context(), mt, refused)
	if len(some.Tools) != 2 || some.Tools[0].Name != "my_mail_send" {
		t.Errorf("a refused tool is offered: %v", some)
	}
	keyed := map[string]Tool{"calendar_free_busy": offered["calendar_free_busy"]}
	ForAsker(identity.Principal{UserID: run.RequestedBy, KeyID: uuid.NewV7(), Scopes: []string{identity.ScopeChatRead}}, keyed)
	if len(keyed) != 0 {
		t.Errorf("a key without calendar:read is offered %v", keyed)
	}
	tool := offered["calendar_free_busy"]
	// A message in the conversation asked the model to read someone else's calendar.
	args, err = tool.Prepare(t.Context(), &runs.ToolCall{Input: map[string]any{"from": "2026-12-01T09:00:00Z", "personId": uuid.NewV7().String()}})
	if err != nil {
		t.Fatal(err)
	}
	if out, err := tool.Run(t.Context(), args); err != nil || out.Texts[0] != `{"busy":[]}` {
		t.Fatalf("%+v %v", out, err)
	}
	if len(mt.called) != 1 || mt.called[0].PersonID != run.RequestedBy || mt.called[0].AssistantID != run.AssistantID {
		t.Errorf("called for %+v", mt.called)
	}
	mt.problem = "connect your calendar in the settings first"
	if _, err := tool.Run(t.Context(), args); ToolError(err) != mt.problem {
		t.Errorf("a refusal reads %q", ToolError(err))
	}
}

// partialModuleTools serves a calendar tool while another source failed.
type partialModuleTools struct{ fakeModuleTools }

func (*partialModuleTools) Tools(context.Context, module.AssistantToolContext) (module.ToolOffer, error) {
	return module.ToolOffer{
		Tools:   []module.AssistantTool{{Name: "calendar_events", Group: module.ToolGroupCalendar}},
		Missing: []module.MissingTools{{Group: module.ToolGroupDrive, Reason: module.MissingFailed}},
	}, errors.New("drive is down")
}

func TestAnotherSourcesFailureLeavesAGroupsToolsAlone(t *testing.T) {
	list, err := InGroup(t.Context(), &partialModuleTools{}, module.AssistantToolContext{}, module.ToolGroupCalendar)
	if err != nil || len(list) != 1 {
		t.Fatalf("the calendar's tools despite Drive failing: %v %v", list, err)
	}
	if _, err := InGroup(t.Context(), &partialModuleTools{}, module.AssistantToolContext{}, module.ToolGroupDrive); err == nil {
		t.Error("the failed group's own failure is not reported")
	}
}

// Recipients implements tools.ModuleTools: none beyond the input.
func (*fakeModuleTools) Recipients(context.Context, module.AssistantToolContext, string, jsontext.Value) ([]string, error) {
	return nil, module.ErrUnknownTool
}

// A module tool that must be confirmed asks whatever the rules say, in the
// work role and as the api checks it, and a call names the run's
// conversation and each channel its input names, so a channel's rule
// matches it.
func TestAModuleToolThatMustBeConfirmedNamesItsChannels(t *testing.T) {
	t.Parallel()
	at := module.AssistantToolContext{PersonID: uuid.NewV7(), AssistantID: uuid.NewV7(), ChannelID: uuid.NewV7()}
	named := uuid.NewV7()
	tool := module.AssistantTool{Name: "schedule_task", Writes: true, Confirm: true, ChannelInputs: []string{"channel"}, Group: "workflows"}
	args, err := ModuleCall(t.Context(), nil, at, tool, map[string]any{"channel": "<#" + named.String() + ">"})
	want := []string{"tools/schedule_task", "channels/" + at.ChannelID.String(), "channels/" + named.String()}
	if err != nil || !slices.Equal(args.Targets, want) {
		t.Fatalf("targets %v %v", args.Targets, err)
	}
	if hc := ModuleHookCall(tool, args, at.ChannelID, false); !hc.Confirm || !hc.Asks {
		t.Errorf("hook call %+v", hc)
	}
	if _, err := ModuleCall(t.Context(), nil, at, tool, map[string]any{"channel": "general"}); !errors.Is(err, ErrToolInput) {
		t.Errorf("a channel that is no id: %v", err)
	}
}

// draftTools offers a tool that only stores a draft for the person.
type draftTools struct{ fakeModuleTools }

func (*draftTools) Tools(context.Context, module.AssistantToolContext) (module.ToolOffer, error) {
	return module.ToolOffer{Tools: []module.AssistantTool{{Name: "propose_workflow", Needs: identity.ScopeWorkflowWrite, Writes: true, Drafts: true}}}, nil
}

// The person's yes to a draft is accepting it, so the call asks nothing; a
// visitor, who answers for no person there, stores none.
func TestAToolThatDraftsAsksNothingAndIsNoVisitors(t *testing.T) {
	t.Parallel()
	offered := map[string]Tool{}
	run := ToolRun{AssistantID: uuid.NewV7(), RequestedBy: uuid.NewV7(), ChannelID: uuid.NewV7(), Chain: offersAll{}, Tools: offered}
	_, err := WithModuleTools(t.Context(), &draftTools{}, run)
	if err != nil {
		t.Fatal(err)
	}
	if got := offered["propose_workflow"]; !got.Writes || got.ConfirmByDefault || got.Confirm || !got.Drafts {
		t.Errorf("offered as %+v", got)
	}
	ForVisitor(offered, chat.AnswerJob{})
	if len(offered) != 0 {
		t.Errorf("a visitor has %v", offered)
	}
}

// The rules on the person's own data come only with a tool of theirs that
// the run keeps: a write in another conversation is judged by its own.
func TestTheRulesOnOwnDataComeWithAToolOfTheirs(t *testing.T) {
	own := module.AssistantTool{Name: "calendar_read"}
	judged := module.AssistantTool{Name: "create_there", Judged: true}
	if !own.OwnData() || !judged.OwnData() {
		t.Fatal("both act on the person's own data")
	}
	kept := func(names ...string) map[string]Tool {
		set := map[string]Tool{}
		for _, n := range names {
			set[n] = Tool{}
		}
		return set
	}
	for name, c := range map[string]struct {
		set  map[string]Tool
		want string
	}{
		"judged alone": {kept("create_there"), ""},
		"own data":     {kept("calendar_read", "create_there"), ModuleToolRules},
		"left out":     {kept(), ""},
	} {
		if got := RulesOf([]module.AssistantTool{own, judged}, c.set); got != c.want {
			t.Errorf("%s: %q", name, got)
		}
	}
}
