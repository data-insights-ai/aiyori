// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package moduletools_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/httpapi/moduletools"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
)

// calendar is a source with one tool for one person; a call for
// "broken" fails with what the model must not read.
type calendar struct{ person uuid.UUID }

func (c calendar) Tools(_ context.Context, at module.AssistantToolContext) (module.ToolOffer, error) {
	if at.PersonID != c.person {
		missing := []module.MissingTools{{Group: module.ToolGroupCalendar, Reason: module.MissingNotConnected}}
		return module.ToolOffer{Missing: missing, Groups: moduletest.ToolGroups[:1]}, nil
	}
	return module.ToolOffer{Tools: []module.AssistantTool{{
		Name: "calendar_free_busy", Group: module.ToolGroupCalendar, Needs: identity.ScopeCalendarRead, Schema: map[string]any{"type": "object"},
	}}}, nil
}

func (c calendar) Call(_ context.Context, at module.AssistantToolContext, name string, input jsontext.Value) (module.ToolResult, error) {
	switch {
	case name != "calendar_free_busy":
		return module.ToolResult{}, module.ErrUnknownTool
	case string(input) == `"broken"`:
		return module.ToolResult{}, errors.New("dial tcp: ada@example.org: connection refused")
	}
	return module.ToolResult{
		Text: `{"busy":[],"input":` + string(input) + `}`, Read: []module.ToolSource{{Name: "Calendar", Link: "https://calendar.google.com"}},
	}, nil
}

// drive is a source with a tool of Drive.
type drive struct{}

func (drive) Tools(context.Context, module.AssistantToolContext) (module.ToolOffer, error) {
	return module.ToolOffer{Tools: []module.AssistantTool{{Name: "drive_search", Group: module.ToolGroupDrive, Needs: identity.ScopeDriveRead}}}, nil
}

func (drive) Call(context.Context, module.AssistantToolContext, string, jsontext.Value) (module.ToolResult, error) {
	return module.ToolResult{Text: "[]"}, nil
}

// A run is offered the person's tools as the key they asked with may
// use them, whichever assistant answers.
func TestARunIsOfferedTheToolsTheKeyMayUse(t *testing.T) {
	t.Parallel()
	person, key := uuid.NewV7(), uuid.NewV7()
	driveOnly := uuid.NewV7()
	session := runs.Run{ID: uuid.NewV7(), RequestedBy: person, State: chat.AnswerWriting, Trigger: runs.TriggerDirect}
	keyed := runs.Run{ID: uuid.NewV7(), RequestedBy: person, State: chat.AnswerWriting, Trigger: runs.TriggerMention}
	answer := func(key uuid.UUID) runs.ToolGrant {
		return runs.ToolGrant{RequestedBy: person, AssistantID: driveOnly, Place: runs.PlaceAnswers, KeyID: key, ExpiresAt: time.Now().Add(time.Minute)}
	}
	srv := httptest.NewServer(moduletools.Handler(moduletools.Ports{
		Settings: limits{},
		Sources:  func() []module.AssistantTools { return []module.AssistantTools{calendar{person}, drive{}} },
		Runs:     recordedRuns{session.ID: session, keyed.ID: keyed}, Grants: grants{session.ID: answer(uuid.UUID{}), keyed.ID: answer(key)},
		Callers: callers{key: {identity.ScopeChatRead}}, Log: slog.New(slog.DiscardHandler),
	}))
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	c := moduletools.NewClient(base, srv.Client())
	if list, err := c.Tools(t.Context(), module.AssistantToolContext{RunID: session.ID}); err != nil || len(list.Tools) != 2 {
		t.Errorf("%+v %v", list, err)
	}
	if list, err := c.Tools(t.Context(), module.AssistantToolContext{RunID: keyed.ID}); err != nil || len(list.Tools) != 0 {
		t.Errorf("a key without calendar:read and drive:read: %+v %v", list, err)
	}
}

// limits are the connectors each assistant may use; any other uses
// every one.
type limits map[uuid.UUID]assistant.ConnectorLimit

func (l limits) Settings(_ context.Context, id uuid.UUID) (assistant.Settings, error) {
	return assistant.Settings{AssistantID: id, Connectors: l[id]}, nil
}

// googleDrive is a built-in connector's source: its Drive tool, and its
// mail missing as not connected.
type googleDrive struct{ connector uuid.UUID }

func (g googleDrive) Tools(context.Context, module.AssistantToolContext) (module.ToolOffer, error) {
	return module.ToolOffer{
		Tools:   []module.AssistantTool{{Name: "drive_read", Group: module.ToolGroupDrive, Connector: g.connector}},
		Missing: []module.MissingTools{{Group: module.ToolGroupMail, Reason: module.MissingNotConnected, Connector: g.connector}},
	}, nil
}

func (googleDrive) Call(context.Context, module.AssistantToolContext, string, jsontext.Value) (module.ToolResult, error) {
	return module.ToolResult{Text: "read"}, nil
}

// An assistant its owner limited to other connectors is offered none of a
// built-in connector's tools, cannot call them, and the run hears why. Lifting
// the limit gives them back.
func TestALimitedAssistantGetsNoToolOfAConnectorItMayNotUse(t *testing.T) {
	t.Parallel()
	person, google, other := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	limited, free := uuid.NewV7(), uuid.NewV7()
	run := func(a uuid.UUID) (runs.Run, runs.ToolGrant) {
		return runs.Run{ID: uuid.NewV7(), RequestedBy: person, State: chat.AnswerWriting, Trigger: runs.TriggerDirect},
			runs.ToolGrant{RequestedBy: person, AssistantID: a, Place: runs.PlaceAnswers, ExpiresAt: time.Now().Add(time.Minute)}
	}
	lr, lg := run(limited)
	fr, fg := run(free)
	srv := httptest.NewServer(moduletools.Handler(moduletools.Ports{
		Settings: limits{limited: {Limited: true, Connectors: []uuid.UUID{other}}},
		Sources:  func() []module.AssistantTools { return []module.AssistantTools{googleDrive{google}} },
		Runs:     recordedRuns{lr.ID: lr, fr.ID: fr}, Grants: grants{lr.ID: lg, fr.ID: fg},
		Callers: callers{}, Log: slog.New(slog.DiscardHandler),
	}))
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	c := moduletools.NewClient(base, srv.Client())
	at := module.AssistantToolContext{RunID: lr.ID}
	list, err := c.Tools(t.Context(), at)
	names := func(o module.ToolOffer) []string {
		var out []string
		for _, t := range o.Tools {
			out = append(out, t.Name)
		}
		return out
	}
	if err != nil || slices.Contains(names(list), "drive_read") {
		t.Errorf("limited: %+v %v", list, err)
	}
	for _, g := range []string{module.ToolGroupDrive, module.ToolGroupMail} {
		if !slices.ContainsFunc(list.Missing, func(m module.MissingTools) bool { return m.Group == g && m.Reason == module.MissingRestricted }) {
			t.Errorf("%s not missing as restricted: %+v", g, list.Missing)
		}
	}
	if _, err := c.Call(t.Context(), at, "drive_read", jsontext.Value("{}"), uuid.UUID{}); err == nil {
		t.Error("a limited assistant called a tool of a connector it may not use")
	}
	if list, err := c.Tools(t.Context(), module.AssistantToolContext{RunID: fr.ID}); err != nil || !slices.Contains(names(list), "drive_read") {
		t.Errorf("unlimited: %+v %v", list, err)
	}
}

// recordedRuns are the runs recorded by id.
type recordedRuns map[uuid.UUID]runs.Run

func (r recordedRuns) Run(_ context.Context, id uuid.UUID) (runs.Run, error) {
	if run, ok := r[id]; ok {
		return run, nil
	}
	return runs.Run{}, assistant.ErrNotFound
}

// grants are what the api granted runs, by run id.
type grants map[uuid.UUID]runs.ToolGrant

func (g grants) ToolGrant(_ context.Context, id uuid.UUID) (runs.ToolGrant, error) {
	if grant, ok := g[id]; ok {
		return grant, nil
	}
	return runs.ToolGrant{}, assistant.ErrNotFound
}

// ofTheirAssistants names in each grant the assistant of its run.
func (g grants) ofTheirAssistants(known recordedRuns) {
	for id, grant := range g {
		grant.AssistantID = known[id].AssistantID
		g[id] = grant
	}
}

// callers are people signed in; keyed ones hold only the scopes given.
type callers map[uuid.UUID][]string

func (c callers) PrincipalOf(_ context.Context, userID, keyID uuid.UUID) (identity.Principal, error) {
	p := identity.Principal{UserID: userID, Role: identity.RoleMember}
	if keyID != (uuid.UUID{}) {
		p.KeyID, p.Scopes = keyID, c[keyID]
	}
	return p, nil
}

func grant(person, key uuid.UUID, place runs.GrantPlace) runs.ToolGrant {
	return runs.ToolGrant{RequestedBy: person, Place: place, KeyID: key, ExpiresAt: time.Now().Add(time.Minute)}
}

// The work role lists and calls the modules' tools through the api for
// a running run, as the person the api granted it for whatever the
// request or the run names, and only those the asking key may use. A
// run the work role wrote itself (no grant, as for a forged command
// answer or an event rule's run), a run whose grant ended, a key without
// the scope, a run that ended or never was reach nothing;
// the model reads that a tool failed, never the error itself.
func TestTheWorkRoleReachesOnlyTheRunsModuleTools(t *testing.T) {
	t.Parallel()
	person, helper := uuid.NewV7(), uuid.NewV7()
	run := func(state chat.AnswerState) runs.Run {
		return runs.Run{ID: uuid.NewV7(), RequestedBy: person, AssistantID: helper, State: state, Trigger: runs.TriggerCommand}
	}
	writing, forged, conversation, keyed, expired, done := run(chat.AnswerWriting), run(chat.AnswerWriting), run(chat.AnswerWriting),
		run(chat.AnswerWriting), run(chat.AnswerWriting), run(chat.AnswerDone)
	// The work role wrote this run for someone else, with a command
	// answer of its own: the api granted it nothing.
	forged.RequestedBy = uuid.NewV7()
	key := uuid.NewV7()
	known := recordedRuns{writing.ID: writing, forged.ID: forged, conversation.ID: conversation, keyed.ID: keyed, expired.ID: expired, done.ID: done}
	granted := grants{
		writing.ID: grant(person, uuid.UUID{}, runs.PlaceCommand), conversation.ID: grant(person, uuid.UUID{}, runs.PlaceCommand),
		keyed.ID: grant(person, key, runs.PlaceCommand), done.ID: grant(person, uuid.UUID{}, runs.PlaceCommand),
	}
	// The work role set an old run writing again: its grant has ended.
	old := grant(person, uuid.UUID{}, runs.PlaceCommand)
	old.ExpiresAt = time.Now().Add(-time.Second)
	granted[expired.ID] = old
	granted.ofTheirAssistants(known)
	srv := httptest.NewServer(moduletools.Handler(moduletools.Ports{
		Settings: limits{},
		Sources:  func() []module.AssistantTools { return []module.AssistantTools{calendar{person}} },
		Runs:     known, Grants: granted, Callers: callers{key: {identity.ScopeChatRead}}, Log: slog.New(slog.DiscardHandler),
	}))
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	c := moduletools.NewClient(base, srv.Client())
	// The work role names another person: the run decides.
	at := module.AssistantToolContext{RunID: writing.ID, PersonID: uuid.NewV7()}
	offer, err := c.Tools(t.Context(), at)
	list := offer.Tools
	if err != nil || len(list) != 1 || list[0].Needs != identity.ScopeCalendarRead || list[0].Group != module.ToolGroupCalendar {
		t.Fatalf("%+v %v", list, err)
	}
	res, err := c.Call(t.Context(), at, "calendar_free_busy", jsontext.Value(`{"from":"x"}`), uuid.UUID{})
	if err != nil || res.Text != `{"busy":[],"input":{"from":"x"}}` || len(res.Read) != 1 || res.Read[0].Link != "https://calendar.google.com" {
		t.Fatalf("%+v %v", res, err)
	}
	var problem *moduletools.ErrTool
	_, err = c.Call(t.Context(), at, "calendar_free_busy", jsontext.Value(`"broken"`), uuid.UUID{})
	if !errors.As(err, &problem) || strings.Contains(problem.ToolProblem(), "ada@") {
		t.Errorf("an unexplained error: %v", err)
	}
	if _, err := c.Call(t.Context(), at, "delete_everything", jsontext.Value(`{}`), uuid.UUID{}); err == nil || errors.As(err, &problem) {
		t.Errorf("an unknown tool: %v", err)
	}
	// The work role tells the model the tools are not available for this
	// request, not that they failed.
	if _, err := c.Tools(t.Context(), module.AssistantToolContext{RunID: forged.ID, PersonID: forged.RequestedBy}); !errors.Is(err, tools.ErrNotGranted) {
		t.Errorf("a run without a grant reached the tools: %v", err)
	}
	for _, id := range []uuid.UUID{forged.ID, keyed.ID} {
		refused(t, c, module.AssistantToolContext{RunID: id, PersonID: person})
	}
	for _, id := range []uuid.UUID{done.ID, expired.ID, uuid.NewV7()} {
		if _, err := c.Tools(t.Context(), module.AssistantToolContext{RunID: id, PersonID: person}); err == nil {
			t.Errorf("run %s reached the tools", id)
		}
	}
	if moduletools.NewClient(nil, srv.Client()) != nil {
		t.Error("a client without the api")
	}
}

// refused checks that the run at is offered no tool and calls none.
func refused(t *testing.T, c *moduletools.Client, at module.AssistantToolContext) {
	t.Helper()
	if list, _ := c.Tools(t.Context(), at); len(list.Tools) != 0 {
		t.Errorf("run %s lists %+v", at.RunID, list)
	}
	var problem *moduletools.ErrTool
	if _, err := c.Call(t.Context(), at, "calendar_free_busy", jsontext.Value(`{}`), uuid.UUID{}); err == nil || errors.As(err, &problem) {
		t.Errorf("run %s called the calendar: %v", at.RunID, err)
	}
}

// The module's fragment lists the routes the handler serves, on the
// internal port.
func TestTheFragmentListsTheToolRoutes(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	var listed []string
	for _, e := range api.Endpoints(spec) {
		if e.Module == "assistant" && strings.Contains(e.Pattern(), "/internal/assistant-tools/") {
			if e.Access != api.AccessInternal {
				t.Errorf("%s: x-access %q, want internal", e.Pattern(), e.Access)
			}
			listed = append(listed, e.Pattern())
		}
	}
	if want := slices.Sorted(slices.Values(moduletools.Patterns)); !slices.Equal(slices.Sorted(slices.Values(listed)), want) {
		t.Errorf("the fragment lists %v, the handler serves %v", listed, want)
	}
}

// holds are the answers held for their person, as chat holds them; an
// answer in closed is no longer open and takes no hold.
type holds struct {
	mu     sync.Mutex
	held   map[uuid.UUID]uuid.UUID
	closed map[uuid.UUID]bool
}

func (h *holds) HoldAnswer(_ context.Context, replyID, forID uuid.UUID) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed[replyID] {
		return chat.ErrAnswerClosed
	}
	h.held[replyID] = forID
	return nil
}

// In a mention, which others read, the work role reaches the asker's own
// data only once the api held the answer for them: from then on its text
// reaches the conversation only as they post it. A run whose answer can
// no longer be held reads nothing. A mention's grant without its asking message reaches
// nothing, unless it is a wake's; a direct message's run holds nothing.
func TestAMentionReadsTheAskersDataOnlyOnceTheAnswerIsHeld(t *testing.T) {
	t.Parallel()
	person, helper := uuid.NewV7(), uuid.NewV7()
	run := func() runs.Run {
		return runs.Run{ID: uuid.NewV7(), RequestedBy: person, AssistantID: helper, State: chat.AnswerWriting}
	}
	mention, unrecorded, direct, closed, woken, unplaced := run(), run(), run(), run(), run(), run()
	shared := grant(person, uuid.UUID{}, runs.PlaceMentions)
	shared.AssistantID, shared.MessageID = helper, uuid.NewV7()
	old := shared
	old.MessageID = uuid.UUID{}
	wake := old
	wake.Woken = true
	nowhere := old
	nowhere.Place = ""
	answer := grant(person, uuid.UUID{}, runs.PlaceAnswers)
	answer.AssistantID = helper
	h := &holds{held: map[uuid.UUID]uuid.UUID{}, closed: map[uuid.UUID]bool{closed.ID: true}}
	srv := httptest.NewServer(moduletools.Handler(moduletools.Ports{
		Settings: limits{},
		Sources:  func() []module.AssistantTools { return []module.AssistantTools{drive{}} },
		Runs:     recordedRuns{mention.ID: mention, unrecorded.ID: unrecorded, direct.ID: direct, closed.ID: closed, woken.ID: woken, unplaced.ID: unplaced},
		Grants:   grants{mention.ID: shared, unrecorded.ID: old, direct.ID: answer, closed.ID: shared, woken.ID: wake, unplaced.ID: nowhere}, Holds: h,
		Callers: callers{}, Log: slog.New(slog.DiscardHandler),
	}))
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	c := moduletools.NewClient(base, srv.Client())
	res, err := c.Call(t.Context(), module.AssistantToolContext{RunID: mention.ID}, "drive_search", jsontext.Value(`{"q":"offer"}`), uuid.UUID{})
	if err != nil || res.Text != "[]" || h.held[mention.ID] != person {
		t.Errorf("the asker's Drive: %+v %v, held %v", res, err, h.held)
	}
	var problem *moduletools.ErrTool
	closedAt := module.AssistantToolContext{RunID: closed.ID}
	if _, err := c.Call(t.Context(), closedAt, "drive_search", jsontext.Value(`{"q":"offer"}`), uuid.UUID{}); !errors.As(err, &problem) {
		t.Errorf("an answer that cannot be held read: %v", err)
	}
	_, err = c.Call(t.Context(), module.AssistantToolContext{RunID: woken.ID}, "drive_search", jsontext.Value(`{"q":"offer"}`), uuid.UUID{})
	if err != nil || h.held[woken.ID] != person {
		t.Errorf("a follow-up in a channel: %v, held %v", err, h.held)
	}
	if _, err := c.Tools(t.Context(), module.AssistantToolContext{RunID: unrecorded.ID}); err == nil {
		t.Error("a mention's grant without its message reached the tools")
	}
	if _, err := c.Tools(t.Context(), module.AssistantToolContext{RunID: unplaced.ID}); err == nil {
		t.Error("a grant of no known place without its message reached the tools")
	}
	res, err = c.Call(t.Context(), module.AssistantToolContext{RunID: direct.ID}, "drive_search", jsontext.Value(`{"q":"x"}`), uuid.UUID{})
	if err != nil || res.Text != "[]" || h.held[direct.ID] != (uuid.UUID{}) {
		t.Errorf("a direct message: %+v %v", res, err)
	}
}

// broken is a source of group that fails to list: after it tried to
// serve the run (tried), or before it knew whether anything applies.
type broken struct {
	group string
	tried bool
}

func (b broken) Tools(context.Context, module.AssistantToolContext) (module.ToolOffer, error) {
	if b.tried {
		return module.Failed(b.group, errors.New("gmail: 503"))
	}
	return module.ToolOffer{}, errors.New("documents: database gone")
}

func (broken) Call(context.Context, module.AssistantToolContext, string, jsontext.Value) (module.ToolResult, error) {
	return module.ToolResult{}, module.ErrUnknownTool
}

// A source that fails takes out its own tools alone, and the run learns
// what it misses and why: a tool the key may not use misses its scope, a
// group the person did not connect is not connected, a source that
// failed serving it failed. A source that failed before it knew
// whether it serves the run is missed by nobody.
func TestARunLearnsWhatItMisses(t *testing.T) {
	t.Parallel()
	person, stranger, key := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	helper := uuid.NewV7()
	run := func(by, assistantID uuid.UUID) runs.Run {
		return runs.Run{ID: uuid.NewV7(), RequestedBy: by, AssistantID: assistantID, State: chat.AnswerWriting}
	}
	all, keyed, unconnected := run(person, helper), run(person, helper), run(stranger, helper)
	granted := grants{
		all.ID: grant(person, uuid.UUID{}, runs.PlaceAnswers), keyed.ID: grant(person, key, runs.PlaceAnswers),
		unconnected.ID: grant(stranger, uuid.UUID{}, runs.PlaceAnswers),
	}
	known := recordedRuns{all.ID: all, keyed.ID: keyed, unconnected.ID: unconnected}
	granted.ofTheirAssistants(known)
	srv := httptest.NewServer(moduletools.Handler(moduletools.Ports{
		Settings: limits{},
		Sources: func() []module.AssistantTools {
			return []module.AssistantTools{broken{group: module.ToolGroupDocuments}, broken{group: module.ToolGroupMail, tried: true}, calendar{person}, drive{}}
		},
		Runs: known, Grants: granted, Callers: callers{key: {identity.ScopeChatRead, identity.ScopeCalendarRead}},
		Log: slog.New(slog.DiscardHandler),
	}))
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	c := moduletools.NewClient(base, srv.Client())
	missing := func(r runs.Run) ([]string, map[string]module.MissingTools) {
		t.Helper()
		offer, err := c.Tools(t.Context(), module.AssistantToolContext{RunID: r.ID})
		if err != nil {
			t.Fatalf("a failing source fails the run's list: %v", err)
		}
		var names []string
		for _, tool := range offer.Tools {
			names = append(names, tool.Name)
		}
		why := map[string]module.MissingTools{}
		for _, m := range offer.Missing {
			why[m.Group] = m
		}
		return names, why
	}
	names, why := missing(all)
	if !slices.Equal(names, []string{"calendar_free_busy", "drive_search"}) || len(why) != 1 || why[module.ToolGroupMail].Reason != module.MissingFailed {
		t.Errorf("all: %v %+v", names, why)
	}
	names, why = missing(keyed)
	noDrive := why[module.ToolGroupDrive]
	if !slices.Equal(names, []string{"calendar_free_busy"}) || noDrive.Reason != module.MissingScope || noDrive.Scope != identity.ScopeDriveRead {
		t.Errorf("keyed: %v %+v", names, why)
	}
	if _, why = missing(unconnected); why[module.ToolGroupCalendar].Reason != module.MissingNotConnected {
		t.Errorf("unconnected: %+v", why)
	}
	// The run reads a group's words as the module that provides it says
	// them.
	offer, err := c.Tools(t.Context(), module.AssistantToolContext{RunID: unconnected.ID})
	if err != nil || !slices.Equal(offer.Groups, moduletest.ToolGroups[:1]) {
		t.Errorf("the groups' words %+v %v", offer.Groups, err)
	}
}

// correspondents is a source of the asker's own mail that names whom a
// reply reaches, and counts how often it was asked.
type correspondents struct{ asked *int }

func (correspondents) Tools(context.Context, module.AssistantToolContext) (module.ToolOffer, error) {
	return module.ToolOffer{Tools: []module.AssistantTool{{Name: "my_mail_send", Group: module.ToolGroupMail}}}, nil
}

func (correspondents) Call(context.Context, module.AssistantToolContext, string, jsontext.Value) (module.ToolResult, error) {
	return module.ToolResult{}, nil
}

func (c correspondents) Recipients(context.Context, module.AssistantToolContext, string, jsontext.Value) ([]string, error) {
	*c.asked++
	return []string{"grace@customer.example"}, nil
}

// Whom a reply reaches is the asker's own data: in a shared run the api
// names it only once the answer is held for them, as it calls the tool;
// a run whose answer can no longer be held learns nothing, and the
// module is not even asked.
func TestASharedRunLearnsTheAskersCorrespondentsOnlyOnceTheAnswerIsHeld(t *testing.T) {
	t.Parallel()
	person, helper := uuid.NewV7(), uuid.NewV7()
	run := func() runs.Run {
		return runs.Run{ID: uuid.NewV7(), RequestedBy: person, AssistantID: helper, State: chat.AnswerWriting}
	}
	mention, closed := run(), run()
	shared := grant(person, uuid.UUID{}, runs.PlaceMentions)
	shared.AssistantID, shared.MessageID = helper, uuid.NewV7()
	h := &holds{held: map[uuid.UUID]uuid.UUID{}, closed: map[uuid.UUID]bool{closed.ID: true}}
	asked := 0
	srv := httptest.NewServer(moduletools.Handler(moduletools.Ports{
		Settings: limits{},
		Sources:  func() []module.AssistantTools { return []module.AssistantTools{correspondents{asked: &asked}} },
		Runs:     recordedRuns{mention.ID: mention, closed.ID: closed},
		Grants:   grants{mention.ID: shared, closed.ID: shared}, Holds: h,
		Callers: callers{}, Log: slog.New(slog.DiscardHandler),
	}))
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	c := moduletools.NewClient(base, srv.Client())
	to, err := c.Recipients(t.Context(), module.AssistantToolContext{RunID: closed.ID}, "my_mail_send", jsontext.Value(`{"mailId":"m1"}`))
	if !errors.Is(err, tools.ErrUnresolved) || len(to) != 0 || asked != 0 {
		t.Errorf("an answer that cannot be held: %v %v, asked %d", to, err, asked)
	}
	to, err = c.Recipients(t.Context(), module.AssistantToolContext{RunID: mention.ID}, "my_mail_send", jsontext.Value(`{"mailId":"m1"}`))
	if err != nil || !slices.Equal(to, []string{"grace@customer.example"}) || h.held[mention.ID] != person {
		t.Errorf("a held answer: %v %v, held %v", to, err, h.held)
	}
}
