// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors_test

import (
	"context"
	"errors"
	"net/url"
	"slices"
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
			if err := w.service.AllowCall(t.Context(), id, c.Digest, false); err != nil {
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

// A remote server does not say which input is a destination: a tool that
// writes, or does not say that it only reads, is guarded once data fills
// one of its inputs, a reading one never.
func TestARemoteWriteWithFilledInputIsGuarded(t *testing.T) {
	w := callable(t)
	call := func(tool string, filled ...string) uuid.UUID {
		t.Helper()
		in := connectors.NewCall{
			ID: uuid.NewV7(), ServerID: w.server.ID, Tool: tool, Input: map[string]string{"to": "bob@example.com"}, Filled: filled, ChannelID: w.channel,
		}
		if err := w.service.StartCall(t.Context(), in); err != nil {
			t.Fatal(err)
		}
		w.workCalls()
		return in.ID
	}
	if c := w.wantCall(call("send"), connectors.CallAsks, ""); c.Guarded {
		t.Errorf("a written input: %+v", c)
	}
	if c := w.wantCall(call("send", "to"), connectors.CallAsks, ""); !c.Guarded || len(w.remote.Called()) != 0 {
		t.Errorf("a filled input: %+v, called %v", c, w.remote.Called())
	}
	w.wantCall(call("search", "to"), connectors.CallSucceeded, "one\ntwo")
}

// The yes for a write is none for a guarded action: a tool that turned
// destructive meanwhile asks again.
func TestAToolThatTurnsGuardedAsksAgain(t *testing.T) {
	w := callable(t)
	id := w.call("send", nil)
	plain := w.wantCall(id, connectors.CallAsks, "")
	w.remote.ToolList[1].Destructive = true
	allow := func(digest string) connectors.Call {
		if err := w.service.AllowCall(t.Context(), id, digest, false); err != nil {
			t.Fatal(err)
		}
		w.workCalls()
		c, err := w.service.CallOf(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	guarded := allow(plain.Digest)
	if guarded.State != connectors.CallAsks || !guarded.Guarded || guarded.Digest == plain.Digest || len(w.remote.Called()) != 0 {
		t.Errorf("%+v, called %v", guarded, w.remote.Called())
	}
	// A yes to what it asked before, seen late, allows nothing.
	if c := allow(plain.Digest); c.State != connectors.CallAsks || len(w.remote.Called()) != 0 {
		t.Errorf("a stale yes: %+v, called %v", c, w.remote.Called())
	}
	if c := allow(guarded.Digest); c.State != connectors.CallSucceeded || len(w.remote.Called()) != 1 {
		t.Errorf("a yes to the guarded call: %+v, called %v", c, w.remote.Called())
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
	unreachable := "did not answer"
	in := connectors.NewCall{ID: uuid.NewV7(), ServerID: w.server.ID, Tool: "search", ChannelID: w.channel}
	if err := w.service.StartCall(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if err := w.runtime.RunCall(t.Context(), in.ID); err == nil || !strings.Contains(err.Error(), unreachable) || strings.Contains(err.Error(), down.Error()) {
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
	// Another job has it out: neither running it nor giving it up touches
	// it, until its job must have been lost.
	for _, job := range []func(context.Context, uuid.UUID) error{w.runtime.RunCall, w.runtime.FailCall} {
		if err := job(t.Context(), in.ID); err != nil {
			t.Fatal(err)
		}
		w.wantCall(in.ID, connectors.CallRunning, "")
	}
	w.now = w.now.Add(31 * time.Minute)
	if err := w.runtime.RunCall(t.Context(), in.ID); err != nil {
		t.Fatal(err)
	}
	if c, err := w.store.Call(t.Context(), in.ID); err != nil || c.State != connectors.CallFailed {
		t.Errorf("an interrupted call: %+v, %v", c, err)
	}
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
	w.wantCall(start("drive_search", w.adaID, uuid.UUID{}, map[string]string{"q": "plan"}), connectors.CallSucceeded, `{"account":"ada@example.com","q":"plan"}`)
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

// A built-in tool's call is judged by whom it really reaches: the people
// of a reply's thread, read again before it goes out; unknown ones, and a
// destination the run's data chose, need a yes to that very call.
func TestABuiltinCallIsJudgedByItsRealRecipients(t *testing.T) {
	w := newWorld(t)
	g, srv := w.withGoogle()
	g.writes = []connectors.BuiltinTool{{
		Name: "mail_send", Group: module.ToolGroupMail, Access: "personalMailSend", Writes: true, Sends: true,
		Destinations: []module.ToolDestination{
			{Input: "to", Kind: module.DestinationMail}, {Input: "reply", Kind: module.DestinationThread, Format: module.IDFormat{ID: "[a-z0-9]+"}},
		},
		Schema: map[string]any{"properties": map[string]any{"to": map[string]any{"type": "array"}}},
	}}
	w.connectGoogle(w.ada, g, srv, "ada@example.com", "personalMailSend")
	start := func(input map[string]string, filled ...string) uuid.UUID {
		t.Helper()
		in := connectors.NewCall{ID: uuid.NewV7(), ServerID: srv.ID, Tool: "mail_send", Input: input, Filled: filled, PersonID: w.adaID}
		if err := w.service.StartCall(t.Context(), in); err != nil {
			t.Fatal(err)
		}
		return in.ID
	}
	asks := func(id uuid.UUID, guarded bool, recipients ...string) connectors.Call {
		t.Helper()
		c := w.wantCall(id, connectors.CallAsks, "")
		if c.Guarded != guarded || !slices.Equal(c.Recipients, recipients) {
			t.Errorf("asks %+v; want guarded %v for %v", c.CallQuestion, guarded, recipients)
		}
		return c
	}
	asks(start(map[string]string{"to": `["Bob <Bob@Example.com>"]`}), false, "bob@example.com")
	asks(start(map[string]string{"to": `["bob@example.com"]`}, "to"), true, "bob@example.com")
	asks(start(map[string]string{"reply": "t1"}), true) // nobody knows its people
	w.wantCall(start(map[string]string{"to": `["bob"]`}), connectors.CallFailed, "")

	g.thread = []string{"Bob@example.com"}
	id := start(map[string]string{"reply": "t1"})
	c := asks(id, false, "bob@example.com")
	g.thread = append(g.thread, "eve@elsewhere.example")
	if err := w.service.AllowCall(t.Context(), id, c.Digest, false); err != nil {
		t.Fatal(err)
	}
	c = asks(id, false, "bob@example.com", "eve@elsewhere.example") // someone joined the thread
	if len(g.calls) != 0 {
		t.Fatalf("called %v", g.calls)
	}
	if err := w.service.AllowCall(t.Context(), id, c.Digest, false); err != nil {
		t.Fatal(err)
	}
	w.wantCall(id, connectors.CallSucceeded, `{"account":"ada@example.com","reply":"t1"}`)
}

// A lookup that began before the yes and ends while the call is out
// settles nothing: the call answers once, and no later yes sends it again.
// The api stopping meanwhile loses no result.
func TestAnotherJobsVerdictDoesNotTouchACallThatIsOut(t *testing.T) {
	w := newWorld(t)
	g, srv := w.withGoogle()
	g.thread = []string{"bob@example.com"}
	g.writes = []connectors.BuiltinTool{{
		Name: "mail_send", Group: module.ToolGroupMail, Access: "personalMailSend", Writes: true, Sends: true,
		Destinations: []module.ToolDestination{{Input: "reply", Kind: module.DestinationThread, Format: module.IDFormat{ID: "[a-z0-9]+"}}},
		Schema:       map[string]any{"type": "object"},
	}}
	w.connectGoogle(w.ada, g, srv, "ada@example.com", "personalMailSend")
	in := connectors.NewCall{ID: uuid.NewV7(), ServerID: srv.ID, Tool: "mail_send", Input: map[string]string{"reply": "t1"}, PersonID: w.adaID}
	out, answer, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	var digest string
	api, stop := context.WithCancel(t.Context())
	g.lookingUp = func() {
		// Meanwhile the next look asks, gets its yes and sends.
		digest = w.wantCall(in.ID, connectors.CallAsks, "").Digest
		g.calling = func() { close(out); <-answer }
		go func() { done <- w.service.AllowCall(api, in.ID, digest, false) }()
		<-out
	}
	if err := w.service.StartCall(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	w.wantCall(in.ID, connectors.CallRunning, "")
	stop()
	close(answer)
	if err := <-done; err != nil {
		t.Error(err)
	}
	if err := w.service.AllowCall(t.Context(), in.ID, digest, false); err != nil {
		t.Fatal(err)
	}
	w.wantCall(in.ID, connectors.CallSucceeded, `{"account":"ada@example.com","reply":"t1"}`)
	if len(g.calls) != 1 {
		t.Errorf("sent %v", g.calls)
	}
}

// What a provider says of a failed call may hold its input or a URL: the
// log names the call, its tool and the kind of failure.
func TestAFailedCallLogsNoneOfTheProvidersWords(t *testing.T) {
	w := newWorld(t)
	g, srv := w.withGoogle()
	w.connectGoogle(w.ada, g, srv, "ada@example.com", "drive")
	g.err = &url.Error{Op: "Get", URL: "https://drive.example/search?q=secret-plan", Err: context.DeadlineExceeded}
	in := connectors.NewCall{ID: uuid.NewV7(), ServerID: srv.ID, Tool: "drive_search", Input: map[string]string{"q": "secret-plan"}, PersonID: w.adaID}
	if err := w.service.StartCall(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	w.wantCall(in.ID, connectors.CallFailed, "")
	log := w.log.String()
	if strings.Contains(log, "secret-plan") || !strings.Contains(log, in.ID.String()) || !strings.Contains(log, "kind=timeout") {
		t.Errorf("logged %s", log)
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
