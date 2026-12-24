// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"errors"
	"slices"
	"uuid"
)

// RunCall makes a queued call of a remote server's tool. A server that
// cannot be reached before the call is an error, so the job tries again;
// the call itself goes out once: one found running was interrupted and
// failed, since it may have acted.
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
		return r.FailCall(ctx, id)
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
	t := offer.Tools[i]
	out := CallOutcome{Guarded: t.Destructive, Group: GroupConnectors}
	if c.asksFirst(t.Writes, out.Guarded) {
		return r.store.SettleCall(ctx, id, CallAsks, out, r.now())
	}
	if ok, err := r.store.BeginCall(ctx, id, r.now()); err != nil || !ok {
		return err
	}
	res, err := r.Call(ctx, run, t, typedInput(t.Schema, c.Input), false)
	state := CallSucceeded
	if err != nil || res.IsError || res.Task != nil {
		state = CallFailed
	} else {
		out.Answer = boundedAnswer(res.Texts)
	}
	// Settled also when the job's time is up: the call went out.
	if settled := r.store.SettleCall(context.WithoutCancel(ctx), id, state, out, r.now()); settled != nil {
		return settled
	}
	return nil
}

// noTool settles a call whose tool the server does not offer; a server
// that failed is tried again.
func (r *Runtime) noTool(ctx context.Context, c Call, offer Offer) error {
	for _, m := range offer.Missing {
		if m.ServerID == c.ServerID && m.Err != nil && !m.NotConnected {
			return m.Err
		}
	}
	return r.FailCall(ctx, c.ID)
}

// FailCall gives a call up, after its last attempt.
func (r *Runtime) FailCall(ctx context.Context, id uuid.UUID) error {
	return r.store.SettleCall(ctx, id, CallFailed, CallOutcome{}, r.now())
}

// run is the call as a run whose scope decides what it may use and whose
// connection signs in, limited to its one server.
func (c Call) run() Run {
	return Run{
		ChannelID: c.ChannelID, PersonID: c.PersonID, Guests: c.Guests, AgentDepth: c.Depth, Limited: true, Only: []uuid.UUID{c.ServerID},
	}
}
