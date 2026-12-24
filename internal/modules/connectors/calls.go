// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// Call is one call of one tool that nobody waits on: a workflow's
// connector step (docs/explanation/workflows.md, "Autonomy"). The work
// role calls a remote server's tool, which alone opens its tokens, the api
// a built-in connector's; who asked hears CallSettled and reads it.
type Call struct {
	NewCall
	State CallState
	// Allowed says who asked has the yes for a call that writes, given for
	// a guarded one when Guarded is set too.
	Allowed bool
	CallOutcome
	CreatedAt time.Time
	// ChangedAt is when it came to its state.
	ChangedAt time.Time
}

// NewCall is a call to make. ID is the caller's, so asking twice calls
// once.
type NewCall struct {
	ID       uuid.UUID
	ServerID uuid.UUID
	// Tool is the tool's name at its server.
	Tool string
	// Input are the tool's inputs as texts, converted to the types its
	// schema names.
	Input map[string]string
	// ChannelID is the channel whose connectors the call may use, PersonID
	// the person whose own.
	ChannelID, PersonID uuid.UUID
	Guests              bool
	Depth               int
	// People are those whose words Input may hold: an erasure of one
	// empties the call.
	People []uuid.UUID
}

// CallOutcome is what a call came to: its answer, or that it needs a yes,
// and then whether its tool is guarded and of which group.
type CallOutcome struct {
	Answer  string
	Guarded bool
	// Group is the tool's group in the trust policy (module.ToolGroup…,
	// "connectors" for a remote server's).
	Group string
}

// CallState is how far a call got.
type CallState string

// The states of a call.
const (
	CallQueued  CallState = "queued"
	CallRunning CallState = "running"
	// CallAsks: its tool writes, or is guarded, and nobody said yes.
	CallAsks      CallState = "asks"
	CallSucceeded CallState = "succeeded"
	CallFailed    CallState = "failed"
)

// CallSettled is the module event of a call that has its answer, failed
// or needs a yes, on identity.ServerTopic: {"type":"connector_call.settled","callId":"…"}.
const CallSettled = "connector_call.settled"

// CallSettledPayload is CallSettled's payload.
func CallSettledPayload(callID uuid.UUID) ([]byte, error) {
	return json.Marshal(map[string]string{"type": CallSettled, "callId": callID.String()}, json.Deterministic(true))
}

// SettledCall is the call a CallSettled names.
func SettledCall(payload []byte) (uuid.UUID, error) {
	var p struct {
		CallID uuid.UUID `json:"callId"`
	}
	err := json.Unmarshal(payload, &p)
	return p.CallID, err
}

// CallStore keeps the calls until they are purged.
type CallStore interface {
	// InsertCall stores a new call as queued; one with its id stays as it is.
	InsertCall(ctx context.Context, c Call) error
	Call(ctx context.Context, id uuid.UUID) (Call, error)
	// AllowCall queues a call that asks, now allowed; false for any other.
	AllowCall(ctx context.Context, id uuid.UUID, guests bool, at time.Time) (bool, error)
	// BeginCall moves a queued call to running; false for any other, so a
	// call goes out once.
	BeginCall(ctx context.Context, id uuid.UUID, at time.Time) (bool, error)
	// SettleCall ends a queued or running call as state (asks, succeeded
	// or failed) and tells CallSettled; a call that settled stays. Only one
	// that asks keeps its input.
	SettleCall(ctx context.Context, id uuid.UUID, state CallState, out CallOutcome, at time.Time) error
	// PurgeCalls deletes the calls answered before settled and every one
	// made before made.
	PurgeCalls(ctx context.Context, settled, made time.Time) error
}

const (
	// maxCallBytes bounds a call's input and the answer it keeps.
	maxCallBytes = 64 << 10
	// callAnswerKept is how long an answer stays for who asked, callKept
	// how long any call does, past the longest run of a workflow.
	callAnswerKept = 7 * 24 * time.Hour
	callKept       = 40 * 24 * time.Hour
	// builtinCallTimeout bounds a built-in connector's call, CallTimeout a
	// remote server's. One that runs longer than callLost was interrupted
	// (its replica went): it failed, and is not made again, since it may
	// have acted.
	builtinCallTimeout = time.Minute
	CallTimeout        = 5 * time.Minute
	callLost           = 30 * time.Minute
)

// GroupConnectors is a remote server's tools' group in the trust policy.
const GroupConnectors = "connectors"

// StartCall makes a call without a caller: who asks checked that it may
// use the connection. ErrNotFound for a server that is gone,
// ErrInvalidInput for an input too large, ErrForbidden in demo mode.
func (s *Service) StartCall(ctx context.Context, in NewCall) error {
	if s.demo {
		return ErrForbidden
	}
	if _, err := s.store.Server(ctx, in.ServerID); err != nil {
		return err
	}
	size := 0
	for name, v := range in.Input {
		size += len(name) + len(v)
	}
	if size > maxCallBytes {
		return invalidField("input", "at most 64 KiB")
	}
	now := s.now()
	if err := s.store.InsertCall(ctx, Call{NewCall: in, State: CallQueued, CreatedAt: now, ChangedAt: now}); err != nil {
		return err
	}
	return s.advanceCall(ctx, in.ID)
}

// CallOf is a call as it stands, ErrNotFound when it is gone. One still
// queued goes on, should its job have been lost, and one whose replica
// went failed.
func (s *Service) CallOf(ctx context.Context, id uuid.UUID) (Call, error) {
	c, err := s.store.Call(ctx, id)
	if err != nil {
		return Call{}, err
	}
	switch {
	case c.State == CallQueued:
		if err := s.advanceCall(ctx, id); err != nil {
			return Call{}, err
		}
	case c.State == CallRunning && s.now().Sub(c.ChangedAt) > callLost:
		if err := s.store.SettleCall(ctx, id, CallFailed, CallOutcome{}, s.now()); err != nil {
			return Call{}, err
		}
	default:
		return c, nil
	}
	return s.store.Call(ctx, id)
}

// AllowCall makes a call that asks go on, with the yes for what it asked
// for: guests says whether a guest is in its channel now.
func (s *Service) AllowCall(ctx context.Context, id uuid.UUID, guests bool) error {
	ok, err := s.store.AllowCall(ctx, id, guests, s.now())
	if err != nil || !ok {
		return err
	}
	return s.advanceCall(ctx, id)
}

// PurgeCalls deletes the calls nobody reads any more.
func (s *Service) PurgeCalls(ctx context.Context) error {
	now := s.now()
	return s.store.PurgeCalls(ctx, now.Add(-callAnswerKept), now.Add(-callKept))
}

// advanceCall has a queued call made: a remote server's by the work role,
// a built-in connector's here.
func (s *Service) advanceCall(ctx context.Context, id uuid.UUID) error {
	c, err := s.store.Call(ctx, id)
	if err != nil || c.State != CallQueued {
		return err
	}
	srv, err := s.store.Server(ctx, c.ServerID)
	if errors.Is(err, ErrNotFound) {
		return s.store.SettleCall(ctx, id, CallFailed, CallOutcome{}, s.now())
	}
	if err != nil {
		return err
	}
	if srv.Kind != KindBuiltin {
		return s.queue.EnqueueCall(ctx, id)
	}
	state, out, err := s.callBuiltin(ctx, srv, c)
	if err != nil || state == "" {
		return err
	}
	return s.store.SettleCall(ctx, id, state, out, s.now())
}

// callBuiltin calls a built-in connector's tool as the call's person, who
// alone has accounts there; a channel's workflow has none. The state is ""
// when another replica makes the call.
func (s *Service) callBuiltin(ctx context.Context, srv Server, c Call) (CallState, CallOutcome, error) {
	b, err := s.builtinOf(srv)
	if err != nil || c.PersonID == (uuid.UUID{}) {
		return CallFailed, CallOutcome{}, nil //nolint:nilerr // a provider not built, or nobody's account: the call can never work
	}
	tools := builtinTools{s}
	offer, err := tools.offer(ctx, b, c.PersonID)
	if err != nil {
		return "", CallOutcome{}, err
	}
	i := slices.IndexFunc(offer.Tools, func(t module.AssistantTool) bool { return t.Name == c.Tool })
	if i < 0 {
		return CallFailed, CallOutcome{}, nil
	}
	t := offer.Tools[i]
	input := typedInput(t.Schema, c.Input)
	out := CallOutcome{Guarded: guardedInput(t, input), Group: t.Group}
	if c.asksFirst(t.Writes || t.Sends, out.Guarded) {
		return CallAsks, out, nil
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return "", CallOutcome{}, err
	}
	if ok, err := s.store.BeginCall(ctx, c.ID, s.now()); err != nil || !ok {
		return "", CallOutcome{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, builtinCallTimeout)
	defer cancel()
	res, err := tools.Call(callCtx, module.AssistantToolContext{PersonID: c.PersonID, Unattended: true}, t.Name, jsontext.Value(raw))
	if err != nil {
		s.log.LogAttrs(ctx, slog.LevelWarn, "a workflow's connector call failed", slog.String("tool", t.Name), slog.Any("error", err))
		return CallFailed, out, nil
	}
	out.Answer = boundedAnswer([]string{res.Text})
	return CallSucceeded, out, nil
}

// asksFirst reports whether the call needs a yes it does not have: for a
// tool that writes, and once more for one that proved guarded only after
// the yes for a plain write.
func (c Call) asksFirst(writes, guarded bool) bool {
	return (writes || guarded) && (!c.Allowed || guarded && !c.Guarded)
}

// guardedInput reports whether a call of t with input is a guarded action
// (docs/explanation/trust-rules.md), or one that asks whatever the rules
// say.
func guardedInput(t module.AssistantTool, input map[string]any) bool {
	return t.Confirm || len(t.Guards) > 0 ||
		slices.ContainsFunc(slices.Collect(maps.Keys(t.GuardWhen)), func(name string) bool { return input[name] == true })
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

// CallProblem is why a workflow's step may not call a tool.
type CallProblem string

// The problems of a step's connector and tool; "" for none.
const (
	// CallNoConnector: no such connector where the workflow runs.
	CallNoConnector CallProblem = "connector"
	// CallNoTool: the built-in connector has no such tool. What a remote
	// server offers only the work role learns, so its tool is checked as
	// it is called.
	CallNoTool CallProblem = "tool"
)

// CheckCall checks what a step names, without a caller: a connector bound
// to the channel or the organization, for a person's own workflow to the
// person or the organization, or a built-in one, which works with a
// person's account alone. With neither channel nor person (a workspace
// workflow, whose channels its label decides) any remote connector passes.
func (s *Service) CheckCall(ctx context.Context, r Run, serverID uuid.UUID, tool string) (CallProblem, error) {
	srv, err := s.store.Server(ctx, serverID)
	if errors.Is(err, ErrNotFound) {
		return CallNoConnector, nil
	}
	if err != nil {
		return "", err
	}
	if srv.Kind == KindBuiltin {
		b, err := s.builtinOf(srv)
		if err != nil || !srv.Enabled || r.PersonID == (uuid.UUID{}) {
			return CallNoConnector, nil //nolint:nilerr // a provider not built reads as none
		}
		if !slices.ContainsFunc(b.Tools(), func(t BuiltinTool) bool { return t.Name == tool }) {
			return CallNoTool, nil
		}
		return "", nil
	}
	if r.PersonID == (uuid.UUID{}) && r.ChannelID == (uuid.UUID{}) {
		return "", nil
	}
	bound, err := s.store.RunConnectors(ctx, r)
	if err != nil {
		return "", fmt.Errorf("list the connectors: %w", err)
	}
	if !slices.ContainsFunc(bound, func(c Connector) bool { return c.ServerID == serverID }) {
		return CallNoConnector, nil
	}
	return "", nil
}

// TitleOf is a connector's title as people know it, "" when it is gone.
func (s *Service) TitleOf(ctx context.Context, serverID uuid.UUID) (string, error) {
	srv, err := s.store.Server(ctx, serverID)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	return srv.Title, err
}
