// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package owntask_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/owntask"
)

type fakes struct {
	person, mine, others, dm uuid.UUID
	taken                    map[string]bool
	created                  []workflows.Request
	createdBy                []identity.Principal
}

func (f *fakes) Create(ctx context.Context, r workflows.Request) (workflows.Workflow, error) {
	if f.taken[r.Name] {
		return workflows.Workflow{}, workflows.ErrNameTaken
	}
	p, _ := identity.PrincipalFrom(ctx)
	f.created, f.createdBy = append(f.created, r), append(f.createdBy, p)
	return workflows.Workflow{Name: r.Name}, nil
}

func (f *fakes) AssistantAccount(_ context.Context, id uuid.UUID) (identity.User, error) {
	switch id {
	case f.mine:
		return identity.User{ID: id, Kind: identity.KindAssistant, OwnerID: &f.person}, nil
	case f.others:
		return identity.User{ID: id, Kind: identity.KindAssistant}, nil
	}
	return identity.User{}, identity.ErrNotFound
}

func (f *fakes) PrincipalOf(_ context.Context, userID, keyID uuid.UUID) (identity.Principal, error) {
	return identity.Principal{UserID: userID, KeyID: keyID, Role: identity.RoleMember}, nil
}

// Channel reads f.dm as the person's direct conversation with their
// assistant, any other as a channel; the port reads, so a list of the
// tools writes nothing.
func (f *fakes) Channel(_ context.Context, id uuid.UUID) (chat.ChannelView, error) {
	if id == f.dm {
		_, key := chat.DirectKey([]uuid.UUID{f.person, f.mine})
		return chat.ChannelView{ID: id, Kind: chat.KindDirect, DirectKey: key}, nil
	}
	return chat.ChannelView{ID: id, Kind: chat.KindPublic}, nil
}

func newFakes() (*fakes, owntask.Source) {
	f := &fakes{person: uuid.NewV7(), mine: uuid.NewV7(), others: uuid.NewV7(), dm: uuid.NewV7(), taken: map[string]bool{}}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	return f, owntask.Source{Workflows: f, Accounts: f, Channels: f, Now: func() time.Time { return now }}
}

// The tool is offered only to a person's own assistant, in their direct
// conversation with it, in a run they wait on.
func TestScheduleTaskIsOfferedToTheOwnAssistantInItsDirectConversation(t *testing.T) {
	f, s := newFakes()
	own := module.AssistantToolContext{PersonID: f.person, AssistantID: f.mine, ChannelID: f.dm}
	cases := map[string]struct {
		at   module.AssistantToolContext
		want bool
	}{
		"own, direct":       {own, true},
		"woken":             {module.AssistantToolContext{PersonID: f.person, AssistantID: f.mine, ChannelID: f.dm, Unattended: true}, false},
		"in a channel":      {module.AssistantToolContext{PersonID: f.person, AssistantID: f.mine, ChannelID: uuid.NewV7()}, false},
		"another's agent":   {module.AssistantToolContext{PersonID: f.person, AssistantID: f.others, ChannelID: f.dm}, false},
		"unknown assistant": {module.AssistantToolContext{PersonID: f.person, AssistantID: uuid.NewV7(), ChannelID: f.dm}, false},
	}
	for name, c := range cases {
		offer, err := s.Tools(t.Context(), c.at)
		if err != nil || (len(offer.Tools) == 1) != c.want {
			t.Errorf("%s: %+v %v", name, offer, err)
		}
		// Every call asks the person, whatever their trust rules, and names
		// the channel it reads for a channel's rule.
		if c.want && (!offer.Tools[0].Confirm || !slices.Equal(offer.Tools[0].ChannelInputs, []string{"channel"})) {
			t.Errorf("%s: the tool %+v", name, offer.Tools[0])
		}
	}
}

// A call sets up the person's own workflow as them, with their key: on
// weekdays at the first run's time in its zone, the agent answers in
// the direct conversation and reads the channel named. A name the person
// holds already gets a number.
func TestScheduleTaskSetsUpThePersonsOwnWorkflow(t *testing.T) {
	f, s := newFakes()
	key, channel := uuid.NewV7(), uuid.NewV7()
	f.taken["Summarize the day"] = true
	at := module.AssistantToolContext{PersonID: f.person, AssistantID: f.mine, ChannelID: f.dm, KeyID: key}
	input := jsontext.Value(`{"at":"2026-12-21T07:30:00Z","instruction":"Summarize the day\nbriefly","repeat":"weekdays",` +
		`"timeZone":"Europe/Vienna","channel":"<#` + channel.String() + `>"}`)
	res, err := s.Call(t.Context(), at, owntask.Name, input)
	if err != nil || len(f.created) != 1 || !strings.Contains(res.Text, "Summarize the day (2)") {
		t.Fatalf("%+v %+v %v", res, f.created, err)
	}
	r, by := f.created[0], f.createdBy[0]
	if r.Scope != workflows.ScopePerson || by.UserID != f.person || by.KeyID != key {
		t.Errorf("created %+v as %+v", r, by)
	}
	var def struct {
		Trigger struct {
			Kind     string   `json:"kind"`
			Times    []string `json:"times"`
			TimeZone string   `json:"timeZone"`
			Weekdays []string `json:"weekdays"`
		} `json:"trigger"`
		Steps []struct {
			Kind, AgentID, Place, Reads string
		} `json:"steps"`
	}
	if err := json.Unmarshal(r.Definition, &def, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	step := def.Steps[0]
	if def.Trigger.Kind != "schedule" || def.Trigger.Times[0] != "08:30" || def.Trigger.TimeZone != "Europe/Vienna" || len(def.Trigger.Weekdays) != 5 ||
		step.Kind != "agent" || step.AgentID != f.mine.String() || step.Place != f.dm.String() || step.Reads != channel.String() {
		t.Errorf("definition %s", r.Definition)
	}
}

// A call the model got wrong (a first run past, or later than the
// schedule's next time, which it cannot start at, among it), or one outside the person's own run, is
// refused in words it may read, and sets up nothing.
func TestScheduleTaskRefusesAWrongCall(t *testing.T) {
	f, s := newFakes()
	at := module.AssistantToolContext{PersonID: f.person, AssistantID: f.mine, ChannelID: f.dm}
	for _, input := range []string{
		`{"at":"tomorrow","instruction":"x","repeat":"daily","timeZone":"UTC"}`,
		`{"at":"2026-12-20T07:30:00Z","instruction":"x","repeat":"daily","timeZone":"UTC"}`,
		`{"at":"2028-01-01T07:30:00Z","instruction":"x","repeat":"daily","timeZone":"UTC"}`,
		`{"at":"2026-12-22T07:30:00Z","instruction":"x","repeat":"daily","timeZone":"UTC"}`,
		`{"at":"2027-01-04T09:00:00Z","instruction":"x","repeat":"weekly","timeZone":"UTC"}`,
		`{"at":"2026-12-21T07:30:00Z","instruction":"x","repeat":"hourly","timeZone":"UTC"}`,
		`{"at":"2026-12-21T07:30:00Z","instruction":"x","repeat":"daily","timeZone":"Mars/Olympus"}`,
	} {
		_, err := s.Call(t.Context(), at, owntask.Name, jsontext.Value(input))
		if _, ok := errors.AsType[*module.ToolProblem](err); !ok {
			t.Errorf("%s: %v", input, err)
		}
	}
	elsewhere := module.AssistantToolContext{PersonID: f.person, AssistantID: f.mine, ChannelID: uuid.NewV7()}
	_, err := s.Call(t.Context(), elsewhere, owntask.Name, jsontext.Value(`{"at":"2026-12-21T07:30:00Z","instruction":"x","repeat":"daily","timeZone":"UTC"}`))
	if !errors.Is(err, module.ErrUnknownTool) || len(f.created) != 0 {
		t.Errorf("elsewhere: %v, created %+v", err, f.created)
	}
}
