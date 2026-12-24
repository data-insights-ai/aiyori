// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"
)

// Call is one call of one tool that nobody waits on: a workflow's
// connector step (docs/explanation/workflows.md, "Autonomy"). The work
// role calls a remote server's tool, which alone opens its tokens, the api
// a built-in connector's; who asked hears CallSettled and reads it.
type Call struct {
	NewCall
	State CallState
	// Allowed says who asked has the yes for the CallQuestion the call
	// asked with; for any other it asks again.
	Allowed bool
	CallOutcome
	// Ended says its step waits for it no more: its words are gone (EndCall).
	Ended     bool
	CreatedAt time.Time
	// ChangedAt is when it came to its state.
	ChangedAt time.Time
}

// NewCall is a call to make. ID is the caller's, so asking twice calls
// once.
type NewCall struct {
	ID       uuid.UUID
	ServerID uuid.UUID
	// WorkflowID is the workflow whose step calls (EndCalls).
	WorkflowID uuid.UUID
	// Tool is the tool's name at its server.
	Tool string
	// Input are the tool's inputs as texts, converted to the types its
	// schema names.
	Input map[string]string
	// Filled names the inputs that hold data, which whoever wrote the call
	// did not write: one that says where the call goes needs a yes to that
	// very call.
	Filled []string
	// ChannelID is the channel whose connectors the call may use, PersonID
	// the person whose own.
	ChannelID, PersonID uuid.UUID
	Guests              bool
	Depth               int
	// People are those whose words Input may hold: an erasure of one
	// empties the call.
	People []uuid.UUID
}

// CallOutcome is what a call came to: its answer, or what it needs a yes
// for.
type CallOutcome struct {
	Answer string
	CallQuestion
}

// CallQuestion is what a call that writes would do, as its yes judges it.
type CallQuestion struct {
	// Group is the tool's group in the trust policy (module.ToolGroup…,
	// "connectors" for a remote server's).
	Group string
	// Guarded says no policy gives the yes, only a person to this very
	// call: a guarded action (docs/explanation/trust-rules.md), a tool that
	// always asks, or a call whose destination is data or unknown.
	Guarded bool
	// Account is the person's account at a built-in connector the call uses.
	Account string
	// Recipients are the mail addresses the call reaches, those a reply's
	// thread or an event stands for included.
	Recipients []string
	// Digest binds a yes to the tool, its input and all of the above.
	Digest string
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
	// AllowCall queues a call that asks with digest, now allowed; false for
	// any other, also one that asks something else by now.
	AllowCall(ctx context.Context, id uuid.UUID, digest string, guests bool, at time.Time) (bool, error)
	// BeginCall moves a queued call to running; false for any other, so a
	// call goes out once.
	BeginCall(ctx context.Context, id uuid.UUID, at time.Time) (bool, error)
	// SettleCall moves a call from its state from to state (asks, succeeded
	// or failed) and tells CallSettled; one in any other state stays, so a
	// job that only judged a queued call (from CallQueued) changes nothing
	// of one another job has out (CallRunning). Only one that asks keeps
	// its input.
	SettleCall(ctx context.Context, id uuid.UUID, from, state CallState, out CallOutcome, at time.Time) error
	// EndCall ends a call nothing waits for any more: one that has not
	// gone out never does, and neither it nor an answer that comes later
	// keeps a word. EndCalls ends a workflow's.
	EndCall(ctx context.Context, id uuid.UUID, at time.Time) error
	EndCalls(ctx context.Context, workflowID uuid.UUID, at time.Time) error
	// PurgeCalls empties the calls answered before settled and deletes
	// every one made before made.
	PurgeCalls(ctx context.Context, settled, made time.Time) error
}

const (
	// maxCallBytes bounds a call's input and the answer it keeps.
	maxCallBytes = 64 << 10
	// callAnswerKept is how long an answer whose step never took it stays
	// (EndCall empties the others at once), callKept how long the row of
	// any call does, past the longest run of a workflow: a call that is
	// gone would be made again.
	callAnswerKept = 24 * time.Hour
	callKept       = 40 * 24 * time.Hour
	// builtinCallTimeout bounds a built-in connector's call. One that runs
	// longer than callLost was interrupted (its replica went): it failed,
	// and is not made again, since it may have acted.
	builtinCallTimeout = time.Minute
	callLost           = 30 * time.Minute
)

// CallTimeout bounds a remote server's call.
const CallTimeout = 5 * time.Minute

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
		if err := s.store.SettleCall(ctx, id, CallRunning, CallFailed, CallOutcome{}, s.now()); err != nil {
			return Call{}, err
		}
	default:
		return c, nil
	}
	return s.store.Call(ctx, id)
}

// AllowCall makes a call that asks go on, with the yes for the question of
// digest (CallQuestion): one that asks something else by now, or that
// ended, stays as it is. guests says whether a guest is in its channel now.
func (s *Service) AllowCall(ctx context.Context, id uuid.UUID, digest string, guests bool) error {
	ok, err := s.store.AllowCall(ctx, id, digest, guests, s.now())
	if err != nil || !ok {
		return err
	}
	return s.advanceCall(ctx, id)
}

// EndCall ends a call its step took the answer of, or waits for no more.
func (s *Service) EndCall(ctx context.Context, id uuid.UUID) error {
	return s.store.EndCall(ctx, id, s.now())
}

// EndCalls ends the calls of a workflow that is deleted.
func (s *Service) EndCalls(ctx context.Context, workflowID uuid.UUID) error {
	return s.store.EndCalls(ctx, workflowID, s.now())
}

// PurgeCalls empties and deletes the calls nobody reads any more.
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
		return s.store.SettleCall(ctx, id, CallQueued, CallFailed, CallOutcome{}, s.now())
	}
	if err != nil {
		return err
	}
	if srv.Kind != KindBuiltin {
		// A yes has a job of its own: the one that asked may still run.
		yes := ""
		if c.Allowed {
			yes = c.Digest
		}
		return s.queue.EnqueueCall(ctx, id, yes)
	}
	return s.callBuiltin(ctx, srv, c)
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
