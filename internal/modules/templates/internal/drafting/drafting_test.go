// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package drafting_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"
	"testing/fstest"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/drafting"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/templatestest"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// workspace is what a caller reads: one agent and what works around it.
type workspace struct {
	agent      assistant.Assistant
	flows      map[uuid.UUID]workflows.Workflow
	sets       map[uuid.UUID]datasets.View
	documents  map[uuid.UUID][2]string
	channels   map[uuid.UUID]chat.Channel
	people     []string
	skillFiles map[string][]byte
}

func (w *workspace) Assistant(_ context.Context, id uuid.UUID) (assistant.Assistant, error) {
	if id != w.agent.ID {
		return assistant.Assistant{}, assistant.ErrNotFound
	}
	return w.agent, nil
}
func (w *workspace) SkillParts() assistant.SkillParts { return skills{workspace: w} }

type skills struct {
	assistant.SkillParts
	*workspace
}

func (s skills) Contents(context.Context, uuid.UUID) (assistant.SkillContents, error) {
	return assistant.SkillContents{Files: s.skillFiles}, nil
}

type flows struct{ *workspace }

func (f flows) Get(_ context.Context, id uuid.UUID) (workflows.Workflow, error) {
	w, ok := f.flows[id]
	if !ok {
		return w, workflows.ErrNotFound
	}
	return w, nil
}

type sets struct{ *workspace }

func (s sets) Get(_ context.Context, id uuid.UUID) (datasets.View, error) {
	d, ok := s.sets[id]
	if !ok {
		return d, datasets.ErrNotFound
	}
	return d, nil
}

type papers struct{ *workspace }

func (p papers) Written(_ context.Context, id uuid.UUID) (uuid.UUID, string, string, error) {
	return sales, p.documents[id][0], p.documents[id][1], nil
}

type rooms struct{ *workspace }

func (r rooms) Channel(_ context.Context, id uuid.UUID) (chat.ChannelView, error) {
	c, ok := r.channels[id]
	if !ok {
		return chat.ChannelView{}, chat.ErrNotFound
	}
	return chat.ChannelView{Channel: c}, nil
}

func (r rooms) Directory(_ context.Context, q channels.DirectoryQuery) (channels.DirectoryPage, error) {
	var out channels.DirectoryPage
	for _, c := range r.channels {
		if c.Kind != chat.KindDirect && c.Archived() == (q.Type == channels.TypeArchived) {
			out.Items = append(out.Items, channels.ListedChannel{Channel: c})
		}
	}
	return out, nil
}

type directory struct{ *workspace }

func (d directory) Names(context.Context) ([]string, error) { return d.people, nil }

var (
	ada, bob, agent        = uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	sales, other           = uuid.NewV7(), uuid.NewV7()
	direct, foreign        = uuid.NewV7(), uuid.NewV7()
	flow, own, figures, wp = uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
)

func newWorkspace() *workspace {
	_, mine := chat.DirectKey([]uuid.UUID{ada, agent})
	_, theirs := chat.DirectKey([]uuid.UUID{ada, bob})
	a := assistant.Assistant{ID: agent, DisplayName: "Sales helper", Instructions: "You help Bob Miller in #sales. " +
		"Ask <@" + bob.String() + "> or bob@acme.test, see https://chat.acme.test/channels/" +
		sales.String() + ". Write {{params.nothing}} as it is. Mill and Bobby stay."}
	return &workspace{
		agent: a, people: []string{"Bob", "Bob Miller", "Sales helper"},
		channels: map[uuid.UUID]chat.Channel{
			sales: {ID: sales, Kind: chat.KindPublic, Name: "sales"}, other: {ID: other, Kind: chat.KindPrivate, Name: "board"},
			direct: {ID: direct, Kind: chat.KindDirect, DirectKey: mine}, foreign: {ID: foreign, Kind: chat.KindDirect, DirectKey: theirs},
		},
		sets: map[uuid.UUID]datasets.View{figures: {DataSet: datasets.DataSet{
			ID: figures, ChannelID: sales, Name: "Bob's figures", Key: "day", Columns: []datasets.Column{{Name: "day", Type: "text"}, {Name: "sum", Type: "number"}},
		}}},
		flows: map[uuid.UUID]workflows.Workflow{
			flow: {ID: flow, Scope: workflows.ScopeChannel, ChannelID: sales, Name: "Sales in #sales", Definition: []byte(`{
				"trigger":{"kind":"schedule","times":["08:30"],"weekdays":["mon","fri"],"timeZone":"Europe/Vienna"},
				"steps":[
					{"id":"ask","kind":"agent","agentId":"` + agent.String() + `","instruction":"Read #sales and #board, then write to Bob Miller about {{trigger.time}}."},
					{"id":"fill","kind":"dataset","dataSet":"` + figures.String() + `","cells":{"day":"{{trigger.time}}","sum":"{{steps.ask.text}}"}},
					{"id":"tell","kind":"post","place":"` + other.String() + `","text":"Done, see #board"}]}`)},
			own: {ID: own, Scope: workflows.ScopePerson, Name: "Mine", Definition: []byte(`{
				"trigger":{"kind":"schedule","times":["08:30"],"weekdays":["mon","fri"],"timeZone":"Europe/Vienna"},
				"steps":[{"id":"note","kind":"post","place":"` + direct.String() + `","text":"Good morning"}]}`)},
		},
		documents:  map[uuid.UUID][2]string{wp: {"Plan of Bob", "See https://chat.acme.test/x and " + figures.String() + " and " + bob.String()}},
		skillFiles: map[string][]byte{"SKILL.md": []byte("---\nname: selling\ndescription: Sells\n---\nAsk Bob Miller.")},
	}
}

func service(t *testing.T, w *workspace) (*drafting.Service, *templates.Service) {
	t.Helper()
	tpl, err := templates.NewService(templates.Ports{
		Owners:  templatestest.Owners(t, workflows.NewService(workflows.Ports{Store: &workflowstest.Store{}}), format{}),
		Shipped: fstest.MapFS{}, Store: &templatestest.Store{}, Audit: templatestest.Audit{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return drafting.NewService(drafting.Ports{
		Catalog: tpl.Catalog(), Assistants: w, Workflows: flows{w}, DataSets: sets{w}, Documents: papers{w}, Chat: rooms{w}, Channels: rooms{w},
		People: directory{w}, Address: "https://chat.acme.test/",
	}), tpl
}

type format struct{}

func (format) CheckSkill(map[string][]byte) error { return nil }

func as(role identity.Role) context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: role})
}

func everything() drafting.Request {
	return drafting.Request{
		AssistantID: agent, Language: "de", Workflows: []uuid.UUID{flow, own}, Skills: []uuid.UUID{uuid.NewV7()}, Documents: []uuid.UUID{wp},
	}
}

// A draft of everything around an agent holds no id, name or address of
// the workspace, and is a template at once.
func TestADraftHoldsNothingOfTheWorkspace(t *testing.T) {
	s, tpl := service(t, newWorkspace())
	raw, err := s.Draft(as(identity.RoleMember), everything())
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, kept := range []uuid.UUID{ada, bob, agent, sales, other, direct, figures} {
		if strings.Contains(text, kept.String()) {
			t.Errorf("keeps the id %s", kept)
		}
	}
	for _, kept := range []string{"Bob Miller ", "Bob Miller.", "Bob's", "acme", "#sales", "#board", "Plan of Bob\"", "{{params.nothing"} {
		if strings.Contains(text, kept) {
			t.Errorf("keeps %q", kept)
		}
	}
	for _, stays := range []string{"Bobby stay", "{{trigger.time}}", "{{steps.ask.text}}", "Europe/Vienna", "08:30", "Uhrzeit", `"id":"sales-helper"`} {
		if !strings.Contains(text, stays) {
			t.Errorf("lost %q", stays)
		}
	}
	problems, err := tpl.Validate(as(identity.RoleMember), raw)
	if err != nil || len(problems) > 0 {
		t.Errorf("the draft is no template: %+v, %v\n%s", problems, err, text)
	}
	again, err := s.Draft(as(identity.RoleMember), everything())
	if err != nil || string(again) != text {
		t.Errorf("drafts another the second time: %v", err)
	}
}

// A channel no longer in use is named in no text either.
func TestADraftNamesNoArchivedChannel(t *testing.T) {
	w := newWorkspace()
	old, since := uuid.NewV7(), time.Now()
	w.channels[old] = chat.Channel{ID: old, Kind: chat.KindPublic, Name: "old-project", ArchivedAt: &since}
	w.agent.Instructions = "Once in #old-project"
	s, _ := service(t, w)
	raw, err := s.Draft(as(identity.RoleMember), drafting.Request{AssistantID: agent, Language: "en"})
	if err != nil || strings.Contains(string(raw), "old-project") || !strings.Contains(string(raw), "Once in #") {
		t.Errorf("%s, %v", raw, err)
	}
}

// Each channel and time is one parameter wherever it stands, the agent is
// added to each channel, and the caller's conversation with it is the
// applier's.
func TestADraftsParametersAndParts(t *testing.T) {
	s, _ := service(t, newWorkspace())
	raw, err := s.Draft(as(identity.RoleMember), everything())
	if err != nil {
		t.Fatal(err)
	}
	var def struct {
		Parameters []map[string]any `json:"parameters"`
		Parts      []map[string]any `json:"parts"`
	}
	if err := json.Unmarshal(raw, &def); err != nil {
		t.Fatal(err)
	}
	var names, kinds []string
	for _, p := range def.Parameters {
		names = append(names, p["name"].(string))
	}
	for _, p := range def.Parts {
		kinds = append(kinds, p["kind"].(string))
	}
	if got := strings.Join(names, " "); got != "channel channel2 timeZone time days" {
		t.Errorf("parameters %s", got)
	}
	if got := strings.Join(kinds, " "); got != "agent membership membership dataset workflow workflow skill document" {
		t.Errorf("parts %s", got)
	}
	if def.Parts[0]["as"] != "conversation" || !strings.Contains(string(raw), `"place":"{{params.conversation}}"`) {
		t.Errorf("the direct conversation: %s", raw)
	}
}

// What no template can hold, what the caller does not read and a guest
// are refused.
func TestWhatIsNotDrafted(t *testing.T) {
	step := func(raw string) []byte {
		return []byte(`{"trigger":{"kind":"member"},"steps":[` + raw + `]}`)
	}
	for name, c := range map[string]struct {
		change func(*workspace, *drafting.Request)
		role   identity.Role
		want   error
	}{
		"a guest":        {func(*workspace, *drafting.Request) {}, identity.RoleGuest, templates.ErrForbidden},
		"another agent":  {func(_ *workspace, r *drafting.Request) { r.AssistantID = bob }, identity.RoleMember, assistant.ErrNotFound},
		"no language":    {func(_ *workspace, r *drafting.Request) { r.Language = "fr" }, identity.RoleMember, templates.ErrInvalidInput},
		"a hidden flow":  {func(w *workspace, _ *drafting.Request) { delete(w.flows, flow) }, identity.RoleMember, workflows.ErrNotFound},
		"a hidden room":  {func(w *workspace, _ *drafting.Request) { delete(w.channels, other) }, identity.RoleMember, chat.ErrNotFound},
		"a binary skill": {func(w *workspace, _ *drafting.Request) { w.skillFiles["a.png"] = []byte{0xff} }, identity.RoleMember, templates.ErrInvalidInput},
		"no text":        {func(w *workspace, _ *drafting.Request) { w.documents[wp] = [2]string{"Plan", ""} }, identity.RoleMember, templates.ErrInvalidInput},
		"a flow with another agent": {func(w *workspace, _ *drafting.Request) {
			w.flows[own] = workflows.Workflow{Scope: workflows.ScopePerson, Definition: step(
				`{"id":"a","kind":"agent","agentId":"` + bob.String() + `","instruction":"x"}`)}
		}, identity.RoleMember, templates.ErrInvalidInput},
		"a conversation with others": {func(w *workspace, _ *drafting.Request) {
			w.flows[own] = workflows.Workflow{Scope: workflows.ScopePerson, Definition: step(`{"id":"a","kind":"post","place":"` + foreign.String() + `","text":"x"}`)}
		}, identity.RoleMember, templates.ErrInvalidInput},
		"a workspace flow": {func(w *workspace, _ *drafting.Request) {
			w.flows[own] = workflows.Workflow{Scope: workflows.ScopeWorkspace, Name: "x", Definition: step(`{"id":"a","kind":"wait","minutes":5}`)}
		}, identity.RoleMember, templates.ErrInvalidInput},
	} {
		w, r := newWorkspace(), everything()
		c.change(w, &r)
		s, _ := service(t, w)
		_, err := s.Draft(as(c.role), r)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
