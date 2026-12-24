// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// How a call is made: a remote server's tool by the work role (RunCall), a
// built-in connector's by the api (callBuiltin). Both ask first by the same
// rule and send what was judged.

// RunCall makes a queued call of a remote server's tool. A server that
// cannot be reached before the call is an error, so the job tries again;
// the call itself goes out once. One found running is another job's (a
// yes has its own), or was interrupted: after callLost it failed, since it
// may have acted.
func (r *Runtime) RunCall(ctx context.Context, id uuid.UUID) error {
	c, err := r.store.Call(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	switch c.State {
	case CallRunning:
		if r.now().Sub(c.ChangedAt) <= callLost {
			return nil
		}
		return r.store.SettleCall(ctx, id, CallRunning, CallFailed, CallOutcome{}, r.now())
	case CallQueued:
	default:
		return nil
	}
	run := c.run()
	offer, err := r.Tools(ctx, run)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(offer.Tools, func(t Tool) bool { return t.ServerID == c.ServerID && (t.Remote == c.Tool || t.Name == c.Tool) })
	if i < 0 {
		return r.noTool(ctx, c, offer)
	}
	return r.callRemote(ctx, run, c, offer.Tools[i])
}

// callRemote calls t for c, or settles that c asks first.
func (r *Runtime) callRemote(ctx context.Context, run Run, c Call, t Tool) error {
	input := typedInput(t.Schema, c.Input)
	// A server does not say which input tells where a call goes, so one
	// that writes with data in any of them may go where data chose. A tool
	// without the read-only hint writes (Tool.Writes).
	guarded := t.Destructive || t.Writes && len(c.Filled) > 0
	q, err := c.asking(CallQuestion{Group: GroupConnectors, Guarded: guarded}, input)
	if err != nil {
		return err
	}
	if c.asksFirst(t.Writes, q) {
		return r.store.SettleCall(ctx, c.ID, CallQueued, CallAsks, CallOutcome{CallQuestion: q}, r.now())
	}
	if ok, err := r.store.BeginCall(ctx, c.ID, r.now()); err != nil || !ok {
		return err
	}
	res, err := r.Call(ctx, run, t, input, false)
	// What it asked goes with its input, once it is answered.
	state, out := CallSucceeded, CallOutcome{}
	if err != nil || res.IsError || res.Task != nil {
		state = CallFailed
	} else {
		out.Answer = boundedAnswer(res.Texts)
	}
	// Settled also when the job's time is up: the call went out.
	if settled := r.store.SettleCall(context.WithoutCancel(ctx), c.ID, CallRunning, state, out, r.now()); settled != nil {
		return settled
	}
	return nil
}

// noTool settles a call whose tool the server does not offer; a server
// that failed is tried again.
func (r *Runtime) noTool(ctx context.Context, c Call, offer Offer) error {
	for _, m := range offer.Missing {
		if m.ServerID == c.ServerID && m.Err != nil && !m.NotConnected {
			return errCallServer
		}
	}
	return r.FailCall(ctx, c.ID)
}

// errCallServer is a server that failed before the call. Its own words
// stay out of the job's error, which is stored and logged.
var errCallServer = errors.New("connectors: the call's server did not answer")

// FailCall gives a call up that never went out, after its last attempt;
// one another job has out stays that job's.
func (r *Runtime) FailCall(ctx context.Context, id uuid.UUID) error {
	return r.store.SettleCall(ctx, id, CallQueued, CallFailed, CallOutcome{}, r.now())
}

// run is the call as a run whose scope decides what it may use and whose
// connection signs in, limited to its one server.
func (c Call) run() Run {
	return Run{
		ChannelID: c.ChannelID, PersonID: c.PersonID, Guests: c.Guests, AgentDepth: c.Depth, Limited: true, Only: []uuid.UUID{c.ServerID},
	}
}

// callBuiltin calls a built-in connector's tool as the call's person, who
// alone has accounts there; a channel's workflow has none. What it finds
// before it sends settles a queued call only: another one may have it out.
func (s *Service) callBuiltin(ctx context.Context, srv Server, c Call) error {
	unsent := func(state CallState, out CallOutcome) error {
		return s.store.SettleCall(ctx, c.ID, CallQueued, state, out, s.now())
	}
	b, err := s.builtinOf(srv)
	if err != nil || c.PersonID == (uuid.UUID{}) {
		return unsent(CallFailed, CallOutcome{}) // a provider not built, or nobody's account: the call can never work
	}
	tools := builtinTools{s}
	offer, err := tools.offer(ctx, b, c.PersonID)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(offer.Tools, func(t module.AssistantTool) bool { return t.Name == c.Tool })
	if i < 0 {
		return unsent(CallFailed, CallOutcome{})
	}
	t := offer.Tools[i]
	at := module.AssistantToolContext{PersonID: c.PersonID, Unattended: true}
	input := typedInput(t.Schema, c.Input)
	q, err := s.builtinQuestion(ctx, tools, at, t, c, input)
	if err != nil {
		s.logCall(ctx, c, err)
		return unsent(CallFailed, CallOutcome{})
	}
	if c.asksFirst(t.Writes || t.Sends, q) {
		return unsent(CallAsks, CallOutcome{CallQuestion: q})
	}
	raw, err := json.Marshal(input, json.Deterministic(true))
	if err != nil {
		return err
	}
	if ok, err := s.store.BeginCall(ctx, c.ID, s.now()); err != nil || !ok {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, builtinCallTimeout)
	defer cancel()
	res, err := tools.Call(callCtx, at, t.Name, jsontext.Value(raw))
	state, out := CallSucceeded, CallOutcome{Answer: boundedAnswer([]string{res.Text})}
	if err != nil {
		s.logCall(ctx, c, err)
		state, out = CallFailed, CallOutcome{CallQuestion: q}
	}
	// Settled also when the api stops meanwhile: the call went out.
	return s.store.SettleCall(context.WithoutCancel(ctx), c.ID, CallRunning, state, out, s.now())
}

// builtinQuestion is what the call of t with input would do, judged as an
// assistant's call is (tools.ModuleCall): input takes its destinations'
// one form and names its account, so what goes out is what was judged, and
// the people a thread or an event stands for are asked of the provider
// each time, right before the call too.
func (s *Service) builtinQuestion(
	ctx context.Context, tools builtinTools, at module.AssistantToolContext, t module.AssistantTool, c Call, input map[string]any,
) (CallQuestion, error) {
	if _, named := input[BuiltinAccountInput]; !named && len(t.Accounts) > 0 {
		input[BuiltinAccountInput] = t.Accounts[0]
	}
	ds, err := t.DestinationsOf(input)
	if err != nil {
		return CallQuestion{}, &module.ToolProblem{Err: err}
	}
	ds = module.ResolveDestinations(ctx, tools, at, t.Name, input, ds)
	q := CallQuestion{Group: t.Group, Guarded: t.Confirm || len(t.GuardsOf(input)) > 0 || slices.Contains(c.Filled, BuiltinAccountInput)}
	for _, d := range t.Destinations {
		q.Guarded = q.Guarded || slices.Contains(c.Filled, d.Input)
	}
	for _, d := range ds {
		q.Guarded = q.Guarded || d.Implicit()
		if d.Kind == module.DestinationMail {
			q.Recipients = append(q.Recipients, d.Value)
		}
	}
	slices.Sort(q.Recipients)
	q.Account, _ = input[BuiltinAccountInput].(string)
	return c.asking(q, input)
}

// asking is q with its digest for a call with input.
func (c Call) asking(q CallQuestion, input map[string]any) (CallQuestion, error) {
	raw, err := json.Marshal([]any{c.ServerID, c.Tool, input, q.Group, q.Guarded, q.Recipients}, json.Deterministic(true))
	sum := sha256.Sum256(raw)
	q.Digest = hex.EncodeToString(sum[:])
	return q, err
}

// asksFirst reports whether the call needs a yes it does not have: for a
// tool that writes or is guarded, unless it was allowed for exactly q.
func (c Call) asksFirst(writes bool, q CallQuestion) bool {
	return (writes || q.Guarded) && (!c.Allowed || c.Digest != q.Digest)
}

// logCall logs that a call failed by its id, its tool and what kind of
// failure it was: a provider's own words may hold its input or a URL.
func (s *Service) logCall(ctx context.Context, c Call, err error) {
	kind := "failed"
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		kind = "timeout"
	case errors.Is(err, ErrNotConnected):
		kind = "notConnected"
	default:
		if _, ok := errors.AsType[*module.ToolProblem](err); ok {
			kind = "refused"
		}
	}
	s.log.LogAttrs(ctx, slog.LevelWarn, "a workflow's connector call failed",
		slog.String("call", c.ID.String()), slog.String("tool", c.Tool), slog.String("kind", kind))
}

// typedInput is a call's input with each text as the type schema names
// for it; one that does not read as that type stays a text, which the
// tool refuses in its own words.
func typedInput(schema map[string]any, input map[string]string) map[string]any {
	props, _ := schema["properties"].(map[string]any)
	out := make(map[string]any, len(input))
	for name, text := range input {
		out[name] = text
		prop, _ := props[name].(map[string]any)
		switch prop["type"] {
		case "boolean":
			if v, err := strconv.ParseBool(strings.TrimSpace(text)); err == nil {
				out[name] = v
			}
		case "integer", "number", "array", "object":
			var v any
			if err := json.Unmarshal([]byte(text), &v); err == nil {
				out[name] = v
			}
		}
	}
	return out
}

// boundedAnswer joins a tool's texts, cut to what a call keeps.
func boundedAnswer(texts []string) string {
	out := strings.Join(texts, "\n")
	if len(out) > maxCallBytes {
		out = strings.ToValidUTF8(out[:maxCallBytes], "")
	}
	return out
}
