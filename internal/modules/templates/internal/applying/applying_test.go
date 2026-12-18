// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// The preview writes nothing and shows each part in the order applying
// creates it: the assistant with its key, the membership, the workflow
// with who pays.
func TestThePreviewShowsEachPartAndWritesNothing(t *testing.T) {
	w := newWorld(t)
	p, err := w.s.Preview(w.as(w.owner), w.standup())
	if err != nil {
		t.Fatal(err)
	}
	if !p.Applicable() || p.Version != 1 || len(p.Parts) != 3 {
		t.Fatalf("preview %+v", p)
	}
	kinds := []string{p.Parts[0].Kind, p.Parts[1].Kind, p.Parts[2].Kind}
	if !slices.Equal(kinds, []string{"assistant", "membership", "workflow"}) {
		t.Errorf("order %v", kinds)
	}
	if a := p.Parts[0].Assistant; a == nil || a.DisplayName != "Standup" || !a.Keyed || a.Keeps || !strings.Contains(a.Instructions, "standup") {
		t.Errorf("assistant %+v", a)
	}
	if p.Parts[1].ChannelID != w.channel || p.Parts[1].AlreadyMember {
		t.Errorf("membership %+v", p.Parts[1])
	}
	wf := p.Parts[2].Workflow
	if wf == nil || wf.Name != "Daily standup" || len(wf.Payers) != 1 || !strings.Contains(string(wf.Definition), `"What blocks you?"`) {
		t.Errorf("workflow %+v", wf)
	}
	if w.assistants.count() != 0 || w.flows.count() != 0 || w.store.Len() != 0 {
		t.Error("the preview wrote")
	}
}

// Applying creates the parts as the caller, the workflow enabled and
// naming the new assistant, stores the row with the version and tells
// the owner; it is audited beside the parts.
func TestApplyingCreatesThePartsAndStoresWhatItCreated(t *testing.T) {
	w := newWorld(t)
	a, err := w.s.Apply(w.as(w.owner), w.standup())
	if err != nil {
		t.Fatal(err)
	}
	if a.Version != 1 || a.TemplateID != "daily-standup" || a.OwnerID != w.owner || a.AppliedBy != w.owner || len(a.Parts) != 3 {
		t.Fatalf("applied %+v", a)
	}
	bot := a.Parts[0].ID
	if _, member := w.channels.role(w.channel, bot); !member || !a.Parts[1].Created {
		t.Error("the assistant is no member")
	}
	r := w.flows.created[0]
	if r.Enabled == nil || !*r.Enabled || !strings.Contains(string(r.Definition), `"assistantId":"`+bot.String()+`"`) {
		t.Errorf("workflow %s", r.Definition)
	}
	if ev := w.store.Events(); len(ev) != 1 || ev[0].OwnerID != w.owner || !slices.Equal(ev[0].Topics(), []string{identity.UserTopic(w.owner)}) {
		t.Errorf("events %+v", ev)
	}
	if !slices.Contains(w.audit.actions(), audit.AssistantTemplateApplied) {
		t.Errorf("audit %v", w.audit.actions())
	}
	got, err := w.s.Get(w.as(w.owner), a.ID)
	if err != nil || got.ID != a.ID {
		t.Errorf("get %+v %v", got, err)
	}
	if _, err := w.s.Get(w.as(w.member), a.ID); !errors.Is(err, templates.ErrNotFound) {
		t.Errorf("another person reads it: %v", err)
	}
	list, next, err := w.s.List(w.as(w.owner), nil, 0)
	if err != nil || len(list) != 1 || next != "" {
		t.Errorf("list %+v %q %v", list, next, err)
	}
}

// A part the caller may not create refuses the whole: a member who does
// not own the channel may not create its workflow, so not even the
// assistant is created.
func TestARefusedPartRefusesTheWholeWithNothingCreated(t *testing.T) {
	w := newWorld(t)
	p, err := w.s.Preview(w.as(w.member), w.standup())
	if err != nil {
		t.Fatal(err)
	}
	if p.Applicable() || p.Parts[2].Refusal == nil || p.Parts[2].Refusal.Code != applying.RefusedForbidden || p.Parts[0].Refusal != nil {
		t.Fatalf("preview %+v", p.Parts)
	}
	_, err = w.s.Apply(w.as(w.member), w.standup())
	var part *templates.PartError
	if !errors.As(err, &part) || part.Index != 2 || part.Created || !errors.Is(err, workflows.ErrForbidden) {
		t.Fatalf("applied: %v", err)
	}
	if w.assistants.count() != 0 || w.flows.count() != 0 || w.store.Len() != 0 {
		t.Error("something was created")
	}
}

// A part that fails after the others were created undoes them in
// reverse: the membership is taken back and the assistant disabled, and
// the answer names the part.
func TestAFailingThirdPartUndoesTheFirstTwo(t *testing.T) {
	w := newWorld(t)
	w.flows.fails = workflows.ErrNameTaken
	_, err := w.s.Apply(w.as(w.owner), w.standup())
	var part *templates.PartError
	if !errors.As(err, &part) || part.Kind != "workflow" || !part.Created || len(part.UndoFailed) != 0 || !errors.Is(err, workflows.ErrNameTaken) {
		t.Fatalf("applied: %v", err)
	}
	if !strings.Contains(err.Error(), "parts/2") || !strings.Contains(err.Error(), "undone") {
		t.Errorf("the answer: %v", err)
	}
	if len(w.assistants.disabled) != 1 || len(w.channels.removed) != 1 || w.channels.removed[0] != w.assistants.disabled[0] {
		t.Errorf("undone: disabled %v, removed %v", w.assistants.disabled, w.channels.removed)
	}
	if w.store.Len() != 0 {
		t.Error("stored")
	}
}

// A request canceled while applying (the client went away) is still
// undone in full: undoing runs on a context that is not canceled.
func TestACanceledRequestIsStillUndone(t *testing.T) {
	w := newWorld(t)
	ctx, cancel := context.WithCancel(w.as(w.owner))
	defer cancel()
	w.flows.afterCreate = cancel
	w.store.Fails = errBroken
	_, err := w.s.Apply(ctx, w.standup())
	if !errors.Is(err, errBroken) {
		t.Fatalf("applied: %v", err)
	}
	if len(w.assistants.disabled) != 1 || len(w.channels.removed) != 1 || len(w.flows.deleted) != 1 {
		t.Errorf("undone: disabled %v, removed %v, deleted %v (%v)", w.assistants.disabled, w.channels.removed, w.flows.deleted, err)
	}
}

// A member who may not remove others takes back their own add of the
// assistant, as the applier: no one acts as the assistant.
func TestAMemberTakesBackTheirOwnAddOfTheAssistant(t *testing.T) {
	w := newWorld(t)
	w.flows.fails = errBroken
	w.channels.members[w.channel][w.member] = chat.RoleMember
	w.flows.channels = &channels{members: map[uuid.UUID]map[uuid.UUID]chat.Role{w.channel: {w.member: chat.RoleOwner}}}
	_, err := w.s.Apply(w.as(w.member), w.standup())
	var part *templates.PartError
	if !errors.As(err, &part) || len(part.UndoFailed) != 0 || len(w.channels.removed) != 1 {
		t.Fatalf("applied: %v, removed %v", err, w.channels.removed)
	}
}

// An assistant that was in the channel before stays after a failed
// apply: applying takes back only a membership it created.
func TestAnAssistantInTheChannelBeforeStaysAfterAFailedApply(t *testing.T) {
	w := newWorld(t)
	w.flows.fails = errBroken
	bot := assistant.Assistant{ID: uuid.NewV7(), DisplayName: "Helper", Provider: "anthropic", Model: "claude-sonnet-5-5"}
	w.assistants.all[bot.ID] = bot
	w.channels.members[w.channel][bot.ID] = chat.RoleMember
	r := w.standup()
	r.Assistant = applying.Choice{ID: bot.ID}
	_, err := w.s.Apply(w.as(w.owner), r)
	var part *templates.PartError
	if !errors.As(err, &part) || len(part.UndoFailed) != 0 {
		t.Fatalf("applied: %v", err)
	}
	if _, in := w.channels.role(w.channel, bot.ID); !in || len(w.channels.removed) != 0 {
		t.Errorf("removed %v", w.channels.removed)
	}
}

// An API key without a part's operation's scope is refused, as that
// operation would refuse it: the template adds no right.
func TestAKeyWithoutAPartsScopeIsRefused(t *testing.T) {
	w := newWorld(t)
	key := w.withKey(w.owner, identity.ScopeTemplateWrite, identity.ScopeAssistantWrite, identity.ScopeAssistantRead, identity.ScopeChatWrite)
	_, err := w.s.Apply(key, w.standup())
	var part *templates.PartError
	if !errors.As(err, &part) || part.Kind != "workflow" || !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("applied: %v", err)
	}
	if w.assistants.count() != 0 {
		t.Error("created the assistant")
	}
	full := w.withKey(w.owner, identity.ScopeTemplateWrite, identity.ScopeAssistantWrite, identity.ScopeAssistantRead,
		identity.ScopeChatWrite, identity.ScopeWorkflowWrite)
	if _, err := w.s.Apply(full, w.standup()); err != nil {
		t.Errorf("with every scope: %v", err)
	}
}

// Applying names the version the preview showed: another is 409, none
// is invalid.
func TestATemplateChangedSinceThePreviewIsStale(t *testing.T) {
	w := newWorld(t)
	r := w.standup()
	r.Version = 2
	if _, err := w.s.Apply(w.as(w.owner), r); !errors.Is(err, templates.ErrStale) {
		t.Errorf("another version: %v", err)
	}
	r.Version = 0
	if _, err := w.s.Apply(w.as(w.owner), r); !errors.Is(err, templates.ErrInvalidInput) {
		t.Errorf("no version: %v", err)
	}
	if w.assistants.count() != 0 {
		t.Error("created")
	}
}

// An existing assistant keeps its instructions, the workflow names it,
// and the applied template is its owner's: the organization's, which the
// admins see.
func TestAnExistingAssistantKeepsItsInstructions(t *testing.T) {
	w := newWorld(t)
	bot := assistant.Assistant{ID: uuid.NewV7(), DisplayName: "Helper"}
	bot.Instructions, bot.Provider, bot.Model = "Be brief.", "anthropic", "claude-sonnet-5-5"
	w.assistants.all[bot.ID] = bot
	r := w.standup()
	r.Assistant = applying.Choice{ID: bot.ID}
	p, err := w.s.Preview(w.as(w.owner), r)
	if err != nil || !p.Applicable() || !p.Parts[0].Assistant.Keeps || p.Parts[0].Assistant.Instructions != "Be brief." {
		t.Fatalf("preview %+v %v", p, err)
	}
	if !strings.Contains(string(p.Parts[2].Workflow.Definition), bot.ID.String()) {
		t.Errorf("the preview's workflow names %s", p.Parts[2].Workflow.Definition)
	}
	a, err := w.s.Apply(w.as(w.owner), r)
	if err != nil || a.Parts[0].Created || a.Parts[0].ID != bot.ID || a.OwnerID != (uuid.UUID{}) {
		t.Fatalf("applied %+v %v", a, err)
	}
	if w.assistants.count() != 1 {
		t.Error("created another assistant")
	}
	if _, err := w.s.Get(w.as(w.admin), a.ID); err != nil {
		t.Errorf("an admin: %v", err)
	}
}

// A value has its problems at its path, an example where a channel goes
// among them, and the choice of the assistant is one or the other.
func TestValuesAndTheChoiceAreChecked(t *testing.T) {
	w := newWorld(t)
	r := w.standup()
	r.Values["channel"] = map[string]any{"example": "Team"}
	r.Assistant.Model = ""
	p, err := w.s.Preview(w.as(w.owner), r)
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{}
	for _, problem := range p.Problems {
		paths = append(paths, problem.Path)
	}
	if !slices.Equal(paths, []string{"/assistant", "/values/channel"}) || len(p.Parts) != 0 {
		t.Errorf("problems %v", paths)
	}
	if _, err := w.s.Apply(w.as(w.owner), r); !errors.Is(err, templates.ErrInvalidInput) {
		t.Errorf("applied: %v", err)
	}
}
