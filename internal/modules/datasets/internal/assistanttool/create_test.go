// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttool_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/datasetstest"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/internal/assistanttool"
)

const tickets = `{"name":"Open tickets","columns":[{"name":"queue","type":"text"},{"name":"open","type":"number"}],"keyColumn":"queue"}`

// answer is the message a run of the assistant writes its answer into.
func answer(h *datasetstest.Harness, as context.Context, room uuid.UUID) uuid.UUID {
	h.T.Helper()
	m, err := h.Messages.Post(as, room, chat.NewMessage{Markdown: "On it."})
	if err != nil {
		h.T.Fatal(err)
	}
	return m.ID
}

func offered(t *testing.T, s assistanttool.Source, at module.AssistantToolContext) bool {
	t.Helper()
	offer, err := s.Tools(t.Context(), at)
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(offer.Tools, func(tool module.AssistantTool) bool { return tool.Name == assistanttool.CreateName })
}

// The assistant creates an empty data set in the run's own channel, in its
// own name, and gets the live blocks its columns can fill.
func TestAnAssistantCreatesADataSetForWhoAsked(t *testing.T) {
	h := datasetstest.NewHarness(t)
	ada, adaID := h.Member()
	botCtx, bot := h.Member()
	room := h.Channel(ada, "room", chat.KindPrivate).ID
	h.Joined(ada, room, bot)
	s := assistanttool.Source{DataSets: h.Service, Accounts: accounts{h}, Chat: h.Stack.Service}
	at := module.AssistantToolContext{PersonID: adaID, AssistantID: bot, ChannelID: room, RunID: answer(h, botCtx, room)}
	if !offered(t, s, at) {
		t.Fatal("not offered to a person who may create one")
	}
	res, err := s.Call(t.Context(), at, assistanttool.CreateName, jsontext.Value(tickets))
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		ID         uuid.UUID         `json:"dataSetId"`
		LiveBlocks map[string]string `json:"liveBlocks"`
	}
	if err := json.Unmarshal([]byte(res.Text), &out); err != nil {
		t.Fatal(err)
	}
	d, err := h.Service.Get(ada, out.ID)
	if err != nil || d.ChannelID != room || d.CreatedBy != bot || d.Audience != datasets.AudienceChannel || d.Key != "queue" || d.Rows != 0 {
		t.Errorf("created %+v, %v", d, err)
	}
	i := slices.IndexFunc(h.Audit.Entries(), func(e audit.Entry) bool { return e.Action == audit.DataSetCreated })
	if i < 0 {
		t.Fatal("creating is not on record")
	}
	e := h.Audit.Entries()[i]
	if e.Actor != bot || e.Details[audit.Run] != at.RunID.String() || e.Details[audit.RequestedBy] != adaID.String() {
		t.Errorf("on record as %+v, want the run and who asked", e)
	}
	want := "[data set](<aiyori:live/data?as=number&columns=open&dataSetId=" + out.ID.String() + ">)"
	if len(out.LiveBlocks) != 4 || out.LiveBlocks["number of open"] != want || out.LiveBlocks["table"] == "" {
		t.Errorf("live blocks %v", out.LiveBlocks)
	}
	for input, says := range map[string]string{
		`{"name":"See https://evil.example","columns":[{"name":"a","type":"text"}]}`: "no URL",
		`{"name":"Open","columns":[]}`:                              "columns",
		`{"name":"Open","columns":[{"name":"a b","type":"text"}]}`:  "letters",
		`{"name":"Open","audience":"own","columns":[{"name":"a"}]}`: "schema",
	} {
		_, err := s.Call(t.Context(), at, assistanttool.CreateName, jsontext.Value(input))
		problem, ok := errors.AsType[*module.ToolProblem](err)
		if !ok || !strings.Contains(problem.Error(), says) {
			t.Errorf("%s: %v", input, err)
		}
	}
}

// The same call again answers the data set it made, until something filled
// it: a repeated call leaves one, not two, and one entry on record.
func TestTheSameCallAgainCreatesNoSecondDataSet(t *testing.T) {
	h := datasetstest.NewHarness(t)
	ada, adaID := h.Member()
	botCtx, bot := h.Member()
	room := h.Channel(ada, "room", chat.KindPrivate).ID
	h.Joined(ada, room, bot)
	s := assistanttool.Source{DataSets: h.Service, Accounts: accounts{h}, Chat: h.Stack.Service}
	at := module.AssistantToolContext{PersonID: adaID, AssistantID: bot, ChannelID: room, RunID: answer(h, botCtx, room)}
	create := func(input string) uuid.UUID {
		t.Helper()
		res, err := s.Call(t.Context(), at, assistanttool.CreateName, jsontext.Value(input))
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			ID uuid.UUID `json:"dataSetId"`
		}
		if err := json.Unmarshal([]byte(res.Text), &out); err != nil {
			t.Fatal(err)
		}
		return out.ID
	}
	first, again := create(tickets), create(tickets)
	if again != first {
		t.Errorf("again: %s, want %s", again, first)
	}
	if other := create(strings.Replace(tickets, `,"keyColumn":"queue"`, "", 1)); other == first {
		t.Error("one without the key is the first one")
	}
	created := 0
	for _, e := range h.Audit.Entries() {
		if e.Action == audit.DataSetCreated {
			created++
		}
	}
	if created != 2 {
		t.Errorf("%d on record, want 2", created)
	}
	if _, err := h.Service.Write(ada, first, []map[string]any{{"queue": "a", "open": 1.0}}); err != nil {
		t.Fatal(err)
	}
	if next := create(tickets); next == first {
		t.Error("a filled data set is answered as an empty one")
	}
}

// Neither the asking person's rights nor the assistant's alone suffice, and
// a run nobody waits for creates none.
func TestADataSetIsCreatedOnlyWhereBothMay(t *testing.T) {
	h := datasetstest.NewHarness(t)
	ada, adaID := h.Member()
	_, benID := h.Member()
	botCtx, bot := h.Member()
	room := h.Channel(ada, "room", chat.KindPrivate).ID
	h.Joined(ada, room, bot)
	alone := h.Channel(ada, "without-the-assistant", chat.KindPrivate).ID
	vault := h.Channel(ada, "vault", chat.KindPrivate).ID
	h.Joined(ada, vault, bot)
	h.Stack.Store.SetEncrypted(vault)
	s := assistanttool.Source{DataSets: h.Service, Accounts: accounts{h}, Chat: h.Stack.Service}
	asked := module.AssistantToolContext{PersonID: adaID, AssistantID: bot, ChannelID: room, RunID: answer(h, botCtx, room)}
	for name, change := range map[string]func(*module.AssistantToolContext){
		"a person who is no member": func(at *module.AssistantToolContext) { at.PersonID = benID },
		"an assistant that is none": func(at *module.AssistantToolContext) { at.ChannelID = alone },
		"an encrypted channel":      func(at *module.AssistantToolContext) { at.ChannelID = vault },
		"nobody who waits":          func(at *module.AssistantToolContext) { at.Unattended = true },
		"a workflow's step":         func(at *module.AssistantToolContext) { at.WorkflowID = uuid.NewV7() },
		"no person":                 func(at *module.AssistantToolContext) { at.PersonID = uuid.UUID{} },
		"no conversation":           func(at *module.AssistantToolContext) { at.ChannelID = uuid.UUID{} },
	} {
		at := asked
		change(&at)
		if offered(t, s, at) {
			t.Errorf("%s: offered", name)
		}
		_, err := s.Call(t.Context(), at, assistanttool.CreateName, jsontext.Value(tickets))
		if _, ok := errors.AsType[*module.ToolProblem](err); !ok {
			t.Errorf("%s: %v", name, err)
		}
	}
	// It read the asking person's own data, and the channel would read of it.
	if err := h.Stack.Store.HoldAnswer(t.Context(), asked.RunID, adaID); err != nil {
		t.Fatal(err)
	}
	_, err := s.Call(t.Context(), asked, assistanttool.CreateName, jsontext.Value(tickets))
	if problem, ok := errors.AsType[*module.ToolProblem](err); !ok || !strings.Contains(problem.Error(), "held") {
		t.Errorf("from a held answer: %v", err)
	}
	for _, channel := range []uuid.UUID{room, alone} {
		page, err := h.Service.List(ada, channel, uuid.UUID{}, 10)
		if err != nil || len(page.Items) != 0 {
			t.Errorf("created %+v, %v", page.Items, err)
		}
	}
}
