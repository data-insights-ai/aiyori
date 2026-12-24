// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors_test

import (
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// call starts a call of the world's server in its channel and works the
// jobs it enqueued.
func (w *world) call(tool string, input map[string]string) uuid.UUID {
	w.t.Helper()
	id := uuid.NewV7()
	in := connectors.NewCall{ID: id, ServerID: w.server.ID, Tool: tool, Input: input, ChannelID: w.channel}
	if err := w.service.StartCall(w.t.Context(), in); err != nil {
		w.t.Fatal(err)
	}
	w.workCalls()
	return id
}

func (w *world) workCalls() {
	w.t.Helper()
	jobs := w.queue.calls
	w.queue.calls = nil
	for _, id := range jobs {
		if err := w.runtime.RunCall(w.t.Context(), id); err != nil {
			w.t.Fatal(err)
		}
	}
}

func (w *world) wantCall(id uuid.UUID, state connectors.CallState, answer string) connectors.Call {
	w.t.Helper()
	c, err := w.service.CallOf(w.t.Context(), id)
	if err != nil || c.State != state || c.Answer != answer {
		w.t.Errorf("the call: %+v, %v; want %s %q", c, err, state, answer)
	}
	return c
}

// callable is a world whose channel is connected to a server with a
// reading, a writing and a destroying tool.
func callable(t *testing.T) *world {
	w := newWorld(t)
	schema := map[string]any{"properties": map[string]any{
		"limit": map[string]any{"type": "integer"}, "deep": map[string]any{"type": "boolean"}, "tags": map[string]any{"type": "array"},
	}}
	w.remote.ToolList = []connectors.RemoteTool{
		{Name: "search", ReadOnly: true, Schema: schema}, {Name: "send"}, {Name: "wipe", Destructive: true},
	}
	w.remote.Result = connectors.RemoteResult{Texts: []string{"one", "two"}}
	w.bind(w.ada, connectors.ScopeChannel, w.channel)
	w.connect(w.ada, connectors.SideChannel, w.channel, connectors.Tokens{Access: "channel-token", Expiry: w.now.Add(time.Hour)})
	return w
}

// A reading tool is called at once with the channel's connection, its
// texts as the types its schema names, and its answer waits for the
// workflow.
func TestAReadingCallAnswersAtOnce(t *testing.T) {
	w := callable(t)
	id := w.call("search", map[string]string{"limit": "3", "deep": "true", "tags": `["a"]`, "query": "3"})
	c := w.wantCall(id, connectors.CallSucceeded, "one\ntwo")
	if len(c.Input) != 0 || len(w.store.Settled()) != 1 {
		t.Errorf("an answered call: %+v, told %v", c, w.store.Settled())
	}
	calls := w.remote.Called()
	if len(calls) != 1 || calls[0].Token != "channel-token" || calls[0].Tasks {
		t.Fatalf("called %+v", calls)
	}
	args := calls[0].Args
	if args["limit"] != float64(3) || args["deep"] != true || args["query"] != "3" {
		t.Errorf("the input: %+v", args)
	}
	if tags, ok := args["tags"].([]any); !ok || len(tags) != 1 {
		t.Errorf("a list: %+v", args["tags"])
	}
}

// A writing tool asks and goes out once allowed, a destroying one says
// that it is guarded, and either goes out once.
func TestAWritingCallAsksFirst(t *testing.T) {
	for tool, guarded := range map[string]bool{"send": false, "wipe": true} {
		w := callable(t)
		id := w.call(tool, map[string]string{"text": "hi"})
		c := w.wantCall(id, connectors.CallAsks, "")
		if c.Guarded != guarded || c.Group != connectors.GroupConnectors || c.Input["text"] != "hi" || len(w.remote.Called()) != 0 {
			t.Errorf("%s asks: %+v, called %v", tool, c, w.remote.Called())
		}
		for range 2 {
			if err := w.service.AllowCall(t.Context(), id, false); err != nil {
				t.Fatal(err)
			}
			w.workCalls()
		}
		w.wantCall(id, connectors.CallSucceeded, "one\ntwo")
		if len(w.remote.Called()) != 1 {
			t.Errorf("%s was called %d times", tool, len(w.remote.Called()))
		}
	}
}

// The yes for a write is none for a guarded action: a tool that turned
// destructive meanwhile asks again.
func TestAToolThatTurnsGuardedAsksAgain(t *testing.T) {
	w := callable(t)
	id := w.call("send", nil)
	w.remote.ToolList[1].Destructive = true
	if err := w.service.AllowCall(t.Context(), id, false); err != nil {
		t.Fatal(err)
	}
	w.workCalls()
	if c := w.wantCall(id, connectors.CallAsks, ""); !c.Guarded || len(w.remote.Called()) != 0 {
		t.Errorf("%+v, called %v", c, w.remote.Called())
	}
}

// A call that cannot work fails: a tool the server does not have, a
// server that is gone, a tool's error, a guest beside the organization's
// connector.
func TestACallThatCannotWorkFails(t *testing.T) {
	w := callable(t)
	w.wantCall(w.call("gone", nil), connectors.CallFailed, "")
	w.remote.Result.IsError = true
	w.wantCall(w.call("search", nil), connectors.CallFailed, "")
	w.remote.Result.IsError = false

	in := connectors.NewCall{ID: uuid.NewV7(), ServerID: uuid.NewV7(), Tool: "search", ChannelID: w.channel}
	if err := w.service.StartCall(t.Context(), in); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("a connector that is gone: %v", err)
	}
	in.ServerID, in.Input = w.server.ID, map[string]string{"text": strings.Repeat("x", 65<<10)}
	if err := w.service.StartCall(t.Context(), in); !errors.Is(err, connectors.ErrInvalidInput) {
		t.Errorf("an input too large: %v", err)
	}

	in.ID, in.Input, in.ChannelID = uuid.NewV7(), nil, uuid.NewV7()
	if err := w.service.StartCall(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	w.workCalls()
	w.wantCall(in.ID, connectors.CallFailed, "") // bound to another channel
}

// A server that cannot be reached is tried again and given up after the
// last attempt; a call interrupted while it was out is not made again.
func TestACallGoesOutOnce(t *testing.T) {
	w := callable(t)
	down := errors.New("server down")
	w.remote.Err = down
	in := connectors.NewCall{ID: uuid.NewV7(), ServerID: w.server.ID, Tool: "search", ChannelID: w.channel}
	if err := w.service.StartCall(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if err := w.runtime.RunCall(t.Context(), in.ID); !errors.Is(err, down) {
		t.Errorf("a server that is down: %v", err)
	}
	w.wantCall(in.ID, connectors.CallQueued, "")
	if err := w.runtime.FailCall(t.Context(), in.ID); err != nil {
		t.Fatal(err)
	}
	w.wantCall(in.ID, connectors.CallFailed, "")

	w.remote.Err = nil
	in.ID = uuid.NewV7()
	if err := w.service.StartCall(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	began, err := w.store.BeginCall(t.Context(), in.ID, w.now)
	if err != nil || !began {
		t.Fatal(began, err)
	}
	w.wantCall(in.ID, connectors.CallRunning, "")
	if err := w.runtime.RunCall(t.Context(), in.ID); err != nil {
		t.Fatal(err)
	}
	w.wantCall(in.ID, connectors.CallFailed, "")
	if len(w.remote.Called()) != 0 {
		t.Errorf("called %v", w.remote.Called())
	}
}

// A built-in connector's tool is called in the api with the account of
// the call's person, and with nobody's in a channel; an input its
// GuardWhen names makes the call guarded.
func TestABuiltinCallUsesThePersonsAccount(t *testing.T) {
	w := newWorld(t)
	g, srv := w.withGoogle()
	g.writes = []connectors.BuiltinTool{{
		Name: "sheets_edit", Group: module.ToolGroupDocuments, Access: "drive", Writes: true, GuardWhen: map[string]module.Guard{"formulas": module.GuardFormulas},
		Schema: map[string]any{"properties": map[string]any{"formulas": map[string]any{"type": "boolean"}}},
	}}
	w.connectGoogle(w.ada, g, srv, "ada@example.com", "drive")
	start := func(tool string, person, channel uuid.UUID, input map[string]string) uuid.UUID {
		t.Helper()
		in := connectors.NewCall{ID: uuid.NewV7(), ServerID: srv.ID, Tool: tool, Input: input, PersonID: person, ChannelID: channel}
		if err := w.service.StartCall(t.Context(), in); err != nil {
			t.Fatal(err)
		}
		return in.ID
	}
	w.wantCall(start("drive_search", w.adaID, uuid.UUID{}, map[string]string{"q": "plan"}), connectors.CallSucceeded, `{"q":"plan"}`)
	w.wantCall(start("drive_search", uuid.UUID{}, w.channel, nil), connectors.CallFailed, "")
	w.wantCall(start("calendar_free_busy", w.adaID, uuid.UUID{}, nil), connectors.CallFailed, "")
	for formulas, guarded := range map[string]bool{"false": false, "true": true} {
		id := start("sheets_edit", w.adaID, uuid.UUID{}, map[string]string{"formulas": formulas})
		if c := w.wantCall(id, connectors.CallAsks, ""); c.Guarded != guarded || c.Group != module.ToolGroupDocuments {
			t.Errorf("formulas %s: %+v", formulas, c)
		}
	}
	if len(g.calls) != 1 || len(w.queue.calls) != 0 {
		t.Errorf("called %v, enqueued %v", g.calls, w.queue.calls)
	}
}

// A step names a connector of its channel, the organization or its
// person; a built-in one only in a person's own workflow, with a tool it
// has.
func TestAStepNamesAConnectorItMayUse(t *testing.T) {
	w := callable(t)
	_, google := w.withGoogle()
	for name, c := range map[string]struct {
		run    connectors.Run
		server uuid.UUID
		tool   string
		want   connectors.CallProblem
	}{
		"its channel's":             {connectors.Run{ChannelID: w.channel}, w.server.ID, "any", ""},
		"another channel's":         {connectors.Run{ChannelID: uuid.NewV7()}, w.server.ID, "any", connectors.CallNoConnector},
		"in every labeled channel":  {connectors.Run{}, w.server.ID, "any", ""},
		"none":                      {connectors.Run{ChannelID: w.channel}, uuid.NewV7(), "any", connectors.CallNoConnector},
		"a person's Google":         {connectors.Run{PersonID: w.adaID}, google.ID, "drive_search", ""},
		"a tool Google has not":     {connectors.Run{PersonID: w.adaID}, google.ID, "drive_melt", connectors.CallNoTool},
		"a channel has no Google":   {connectors.Run{ChannelID: w.channel}, google.ID, "drive_search", connectors.CallNoConnector},
		"a workspace has no Google": {connectors.Run{}, google.ID, "drive_search", connectors.CallNoConnector},
	} {
		got, err := w.service.CheckCall(t.Context(), c.run, c.server, c.tool)
		if err != nil || got != c.want {
			t.Errorf("%s: %q, %v; want %q", name, got, err, c.want)
		}
	}
}
