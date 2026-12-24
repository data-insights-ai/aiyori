// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package moduletools brings the other modules' assistant tools
// (module.AssistantTools) to the work role's runs: the api lists and
// calls them on its internal port (Handler), where the modules hold the
// secrets their tools need, and the work role reaches them there with its
// own certificate (Client, ADR 0004).
package moduletools

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// The routes on the api's internal port (x-access internal).
const (
	listPath       = "/internal/assistant-tools/list"
	callPath       = "/internal/assistant-tools/call"
	recipientsPath = "/internal/assistant-tools/recipients"
	usesPath       = "/internal/assistant-tools/trust-uses"
)

// Patterns are the routes Handler serves.
var Patterns = []string{"POST " + listPath, "POST " + callPath, "POST " + recipientsPath, "POST " + usesPath}

// maxResult bounds a tool's result read back, as a connector's.
const maxResult = 1 << 20

// callRequest is a call of a tool for a run.
type callRequest struct {
	At    module.AssistantToolContext `json:"at"`
	Name  string                      `json:"name"`
	Input jsontext.Value              `json:"input"`
	// Confirmation is the person's yes to this call, which the api checks
	// and spends before it runs a call that needs one (cleared).
	Confirmation uuid.UUID `json:"confirmation,omitzero"`
}

// callAnswer is a call's result: the text the model reads, or the problem
// it gets instead.
type callAnswer struct {
	module.ToolResult
	Problem string `json:"problem,omitempty"`
}

// recipientsAnswer is whom a call reaches, or that it is unknown.
type recipientsAnswer struct {
	To      []string `json:"to"`
	Unknown bool     `json:"unknown,omitempty"`
}

// Runs read a recorded run; the assistant's postgres store answers it.
type Runs interface {
	Run(ctx context.Context, id uuid.UUID) (runs.Run, error)
}

// Grants read what the api granted a run (runs.ToolGrant); only the
// api writes them.
type Grants interface {
	ToolGrant(ctx context.Context, runID uuid.UUID) (runs.ToolGrant, error)
}

// Holds hold an answer for the person it is for (chat's answers
// service): from then on its text reaches the conversation only as they
// post it.
type Holds interface {
	HoldAnswer(ctx context.Context, replyID, forID uuid.UUID) error
}

// Settings read an assistant's settings: the connectors its owner lets
// it use (assistant.ConnectorLimit).
type Settings interface {
	Settings(ctx context.Context, assistantID uuid.UUID) (assistant.Settings, error)
}

// Callers are the people as they asked, with the key they asked with.
type Callers interface {
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
}

// Ports are what Handler reads: the modules' tools, bound late as every
// module is built by the time the api serves, the runs, their grants and
// who asked.
type Ports struct {
	Sources func() []module.AssistantTools
	Runs    Runs
	Grants  Grants
	Holds   Holds
	Callers Callers
	Rules   Rules
	// Settings limit a run to the connectors its assistant may use.
	Settings Settings
	Log      *slog.Logger
	// Now is the clock grants expire by; nil is time.Now.
	Now func() time.Time
}

// grantedRun is a run as the api granted it: the context its tools act
// in, what the asker may use, and whether others read the answer.
type grantedRun struct {
	at module.AssistantToolContext
	// asker is the person as they asked.
	asker identity.Principal
	// shared is a mention's run: its answer goes where others read it,
	// and the run read their messages.
	shared bool
	// limit is which connectors the run's assistant may use.
	limit assistant.ConnectorLimit
	// scope is whose rules the run passes, as the work role binds them
	// (runs.HookScopeOf); unattended says nobody waits on it (a wake, a
	// command), where fewer trust rules hold.
	scope      runs.RunScope
	unattended bool
}

// granted is the run at names as the api granted it, and the tools it may
// have. Its person, assistant and channel are the grant's, whatever the
// request says, and only while the run writes and its grant lasts: a
// certificate of the work role reads a person's data only for a run the
// api started for that person. The work role writes runs and command
// answers, never grants, so it cannot mint one. A tool is the run's when
// the key that asked holds its scope; which tools a person has follows
// what they connected (the connectors module). A mention's grant without the asking message recorded
// with it is refused, unless it is a wake's (runs.ToolGrant.Woken).
func (p Ports) granted(ctx context.Context, at module.AssistantToolContext) (grantedRun, bool) {
	run, err := p.Runs.Run(ctx, at.RunID)
	if err != nil || run.State != chat.AnswerWriting {
		return grantedRun{}, false
	}
	g, err := p.Grants.ToolGrant(ctx, run.ID)
	// Only a place known to be private skips the hold: any other is shared.
	shared := g.Place != runs.PlaceAnswers && g.Place != runs.PlaceCommand
	if err != nil || !p.now().Before(g.ExpiresAt) || shared && g.MessageID == (uuid.UUID{}) && !g.Woken {
		return grantedRun{}, false
	}
	asker, err := p.Callers.PrincipalOf(ctx, g.RequestedBy, g.KeyID)
	if err != nil {
		return grantedRun{}, false
	}
	// The assistant's settings as they are now: a limit set during the run
	// holds from its next list or call on.
	settings, err := p.Settings.Settings(ctx, g.AssistantID)
	if err != nil {
		return grantedRun{}, false
	}
	return grantedRun{
		at: module.AssistantToolContext{
			RunID: run.ID, PersonID: g.RequestedBy, AssistantID: g.AssistantID, ChannelID: g.ChannelID, KeyID: g.KeyID,
			Unattended: g.Woken || g.Place == runs.PlaceCommand,
			WorkflowID: g.WorkflowID, RunDepth: g.RunDepth,
		},
		asker:  asker,
		shared: shared,
		limit:  settings.Connectors,
		scope:  scopeOf(g),
		// A woken run and a command wait for nobody (answering.looping.canAsk).
		unattended: g.Woken || g.Place == runs.PlaceCommand,
	}, true
}

func (p Ports) now() time.Time {
	if p.Now == nil {
		return time.Now()
	}
	return p.Now()
}

// tools are the run's tools now, and what it misses: a tool of a
// connector the assistant's owner limited it from, missing as restricted
// whatever else the source says of it; what the sources miss (an account
// not connected, a provider turned off), in their groups' words; and a tool whose scope the
// asking key lacks, missing that scope. A source that failed is logged
// with the run.
func (p Ports) tools(ctx context.Context, run grantedRun) module.ToolOffer {
	offer, err := Local(p.Sources).Tools(ctx, run.at)
	if err != nil {
		// The sources that failed took out their own tools alone.
		p.Log.LogAttrs(ctx, slog.LevelWarn, "list the modules' assistant tools", slog.String("run", run.at.RunID.String()), slog.Any("error", err))
	}
	out := module.ToolOffer{Groups: offer.Groups}
	miss := func(m module.MissingTools) {
		if !slices.ContainsFunc(out.Missing, func(o module.MissingTools) bool { return o.Group == m.Group }) {
			out.Missing = append(out.Missing, m)
		}
	}
	limited := func(connector uuid.UUID) bool {
		return connector != (uuid.UUID{}) && !run.limit.Allows(connector)
	}
	for _, t := range offer.Tools {
		switch {
		case limited(t.Connector):
			miss(module.MissingTools{Group: t.Group, Reason: module.MissingRestricted, Connector: t.Connector})
		case t.Needs != "" && !run.asker.Allows(t.Needs):
			miss(module.MissingTools{Group: t.Group, Reason: module.MissingScope, Scope: t.Needs})
		default:
			out.Tools = append(out.Tools, t)
		}
	}
	for _, m := range offer.Missing {
		if limited(m.Connector) {
			m = module.MissingTools{Group: m.Group, Reason: module.MissingRestricted, Connector: m.Connector}
		}
		miss(m)
	}
	return out
}

// unheld is what the model reads of a call of the person's own data in a
// shared conversation whose answer could not be held for them.
const unheld = "the answer is no longer open; the person's own data is not read for it"

// toolFailed is what the model reads of an error the module does not
// explain (a database's, a network's), which may name what it must not.
const toolFailed = "the tool failed; try again later"

// Handler lists and calls the modules' tools for the work role's running
// runs, each only the tools the run may have (404 for any other).
func Handler(p Ports) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(Patterns[0], func(w http.ResponseWriter, r *http.Request) {
		var at module.AssistantToolContext
		if err := json.UnmarshalRead(io.LimitReader(r.Body, 1<<16), &at); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		run, ok := p.granted(r.Context(), at)
		if !ok {
			http.NotFound(w, r)
			return
		}
		write(w, p.tools(r.Context(), run))
	})
	mux.HandleFunc(Patterns[1], func(w http.ResponseWriter, r *http.Request) {
		var c callRequest
		if err := json.UnmarshalRead(io.LimitReader(r.Body, 1<<20), &c); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		run, ok := p.granted(r.Context(), c.At)
		if !ok {
			http.NotFound(w, r)
			return
		}
		p.call(w, r, run, c)
	})
	mux.HandleFunc(Patterns[2], func(w http.ResponseWriter, r *http.Request) {
		var c callRequest
		if err := json.UnmarshalRead(io.LimitReader(r.Body, 1<<20), &c); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		run, ok := p.granted(r.Context(), c.At)
		if !ok {
			http.NotFound(w, r)
			return
		}
		switch _, how := p.reach(r.Context(), run, c.Name); how {
		case unknownTool:
			http.NotFound(w, r)
			return
		case notHeld:
			// Whom the person writes with is their own data as much as
			// what they write.
			write(w, recipientsAnswer{Unknown: true})
			return
		case reachable:
		}
		to, err := Local(p.Sources).Recipients(r.Context(), run.at, c.Name, c.Input)
		if err != nil {
			// The assistant counts the call's recipients as unknown and
			// outside: a failure here only makes it ask (docs/explanation/trust-rules.md).
			p.Log.LogAttrs(r.Context(), slog.LevelWarn, "a module tool's recipients", slog.String("tool", c.Name), slog.Any("error", err))
			write(w, recipientsAnswer{Unknown: true})
			return
		}
		write(w, recipientsAnswer{To: to})
	})
	mux.HandleFunc(Patterns[3], p.trustUses)
	return mux
}

// reached is whether a run may reach a tool's module: a call and the
// question whom it reaches pass the same gate.
type reached int

const (
	reachable reached = iota
	unknownTool
	notHeld
)

// reach is whether run may use the tool name, and the tool: one it has,
// and in a shared run only once the answer is held for the asker, as
// a module's tool reads their own data (Holds, module.AssistantTool.OwnData).
func (p Ports) reach(ctx context.Context, run grantedRun, name string) (module.AssistantTool, reached) {
	list := p.tools(ctx, run).Tools
	i := slices.IndexFunc(list, func(t module.AssistantTool) bool { return t.Name == name })
	if i < 0 {
		return module.AssistantTool{}, unknownTool
	}
	if run.shared && list[i].OwnData() {
		if err := p.Holds.HoldAnswer(ctx, run.at.RunID, run.at.PersonID); err != nil {
			p.Log.LogAttrs(ctx, slog.LevelWarn, "hold an answer for its person", slog.Any("error", err))
			return module.AssistantTool{}, notHeld
		}
	}
	return list[i], reachable
}

// call runs a tool the run may have; the model reads a refusal the module
// explains (module.ToolProblem), and of any other error only that it
// failed. In a shared run, a tool that reads the asker's own data runs
// only once the run's answer is held for them (Holds): its text then
// reaches the conversation only as they post it, so what the tool read
// cannot be posted by the model, nor by a message there telling it to. A
// write runs only as the rules let it (cleared).
func (p Ports) call(w http.ResponseWriter, r *http.Request, run grantedRun, c callRequest) {
	t, how := p.reach(r.Context(), run, c.Name)
	switch how {
	case unknownTool:
		http.NotFound(w, r)
		return
	case notHeld:
		write(w, callAnswer{Problem: unheld})
		return
	case reachable:
	}
	if !t.OwnData() {
		run.at.Material = foreign.Claimed(c.At.Material)
	}
	input := c.Input
	if t.Writes {
		var refused string
		if input, refused = p.cleared(r.Context(), run, t, c); refused != "" {
			write(w, callAnswer{Problem: refused})
			return
		}
	}
	res, err := Local(p.Sources).Call(r.Context(), run.at, c.Name, input, uuid.UUID{})
	var problem *module.ToolProblem
	switch {
	case errors.Is(err, module.ErrUnknownTool):
		http.NotFound(w, r)
	case errors.As(err, &problem):
		write(w, callAnswer{Problem: problem.Error()})
	case err != nil:
		p.Log.LogAttrs(r.Context(), slog.LevelError, "a module's assistant tool", slog.String("tool", c.Name), slog.Any("error", err))
		write(w, callAnswer{Problem: toolFailed})
	default:
		write(w, callAnswer{ToolResult: res})
	}
}

func write(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.MarshalWrite(w, v)
}

// Local asks the sources in the process: what the api's handler does.
type Local func() []module.AssistantTools

// Tools lists every source's tools for the run, the first of a name
// only, and what the sources miss.
func (l Local) Tools(ctx context.Context, at module.AssistantToolContext) (module.ToolOffer, error) {
	return module.AssistantToolSources(l()).Tools(ctx, at)
}

// Call calls the first source that has the tool, and takes no yes: it
// runs in the api, and calls only for the work role, after the handler
// judged a write (cleared); the api's commands only list tools with it.
func (l Local) Call(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value, _ uuid.UUID) (module.ToolResult, error) {
	return module.AssistantToolSources(l()).Call(ctx, at, name, input)
}

// Recipients asks the first source that has the tool whom its call
// reaches.
func (l Local) Recipients(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value) ([]string, error) {
	return module.AssistantToolSources(l()).Recipients(ctx, at, name, input)
}
