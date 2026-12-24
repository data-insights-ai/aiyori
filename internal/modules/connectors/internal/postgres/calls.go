// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/postgres/gen"
)

// InsertCall implements connectors.CallStore.
func (s *Connectors) InsertCall(ctx context.Context, c connectors.Call) error {
	input, err := json.Marshal(c.Input)
	if err != nil {
		return fmt.Errorf("encode the call's input: %w", err)
	}
	return s.changes.q(ctx).InsertCall(ctx, gen.InsertCallParams{
		ID: c.ID, WorkflowID: c.WorkflowID, ServerID: c.ServerID, Tool: c.Tool, Input: input, ChannelID: nullable(c.ChannelID), PersonID: nullable(c.PersonID),
		Guests: c.Guests, Depth: int32(c.Depth), //nolint:gosec // bounded by the runs' depth
		People: listed(c.People), Filled: listed(c.Filled), State: string(c.State), CreatedAt: c.CreatedAt, ChangedAt: c.ChangedAt,
	})
}

// Call implements connectors.CallStore.
func (s *Connectors) Call(ctx context.Context, id uuid.UUID) (connectors.Call, error) {
	r, err := s.changes.q(ctx).Call(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return connectors.Call{}, connectors.ErrNotFound
	}
	if err != nil {
		return connectors.Call{}, err
	}
	out := connectors.Call{
		ID: r.ID, WorkflowID: r.WorkflowID, ServerID: r.ServerID, Tool: r.Tool, ChannelID: valueOf(r.ChannelID), PersonID: valueOf(r.PersonID),
		Guests: r.Guests, Depth: int(r.Depth), People: r.People, Filled: r.Filled,
		State: connectors.CallState(r.State), Allowed: r.Allowed, Ended: r.Ended,
		CallOutcome: connectors.CallOutcome{
			Answer: r.Answer, Group: r.ToolGroup, Guarded: r.Guarded, Recipients: r.Recipients, Digest: r.Digest, Account: r.Account,
		},
		CreatedAt: r.CreatedAt, ChangedAt: r.ChangedAt,
	}
	if err := json.Unmarshal(r.Input, &out.Input); err != nil {
		return connectors.Call{}, fmt.Errorf("decode the call's input: %w", err)
	}
	return out, nil
}

// AllowCall implements connectors.CallStore.
func (s *Connectors) AllowCall(ctx context.Context, id uuid.UUID, digest string, guests bool, at time.Time) (bool, error) {
	n, err := s.changes.q(ctx).AllowCall(ctx, gen.AllowCallParams{ID: id, Digest: digest, Guests: guests, ChangedAt: at})
	return n > 0, err
}

// BeginCall implements connectors.CallStore.
func (s *Connectors) BeginCall(ctx context.Context, id uuid.UUID, at time.Time) (bool, error) {
	n, err := s.changes.q(ctx).BeginCall(ctx, gen.BeginCallParams{ID: id, ChangedAt: at})
	return n > 0, err
}

// SettleCall implements connectors.CallStore.
func (s *Connectors) SettleCall(
	ctx context.Context, id uuid.UUID, from, state connectors.CallState, out connectors.CallOutcome, at time.Time,
) error {
	return s.changes.db.InTx(ctx, func(ctx context.Context) error {
		n, err := s.changes.q(ctx).SettleCall(ctx, gen.SettleCallParams{
			ID: id, FromState: string(from), State: string(state), Guarded: out.Guarded, ToolGroup: out.Group, Answer: out.Answer, ChangedAt: at,
			Recipients: listed(out.Recipients), Digest: out.Digest, Account: out.Account,
		})
		if err != nil || n == 0 {
			return err
		}
		return s.changes.settled(ctx, id)
	})
}

// PurgeCalls implements connectors.CallStore.
func (s *Connectors) PurgeCalls(ctx context.Context, settled, made time.Time) error {
	if err := s.changes.q(ctx).EmptyAnsweredCalls(ctx, settled); err != nil {
		return fmt.Errorf("empty the answered calls: %w", err)
	}
	return s.changes.q(ctx).PurgeCalls(ctx, made)
}

// EndCall implements connectors.CallStore.
func (s *Connectors) EndCall(ctx context.Context, id uuid.UUID, at time.Time) error {
	return s.changes.q(ctx).EndCall(ctx, gen.EndCallParams{ID: id, ChangedAt: at})
}

// EndCalls implements connectors.CallStore.
func (s *Connectors) EndCalls(ctx context.Context, workflowID uuid.UUID, at time.Time) error {
	return s.changes.q(ctx).EndCalls(ctx, gen.EndCallsParams{WorkflowID: workflowID, ChangedAt: at})
}

// emptyCalls takes a person's words out of the calls, giving up those
// still open, whose workflows hear it, in ctx's transaction.
func (c changes) emptyCalls(ctx context.Context, userID uuid.UUID) error {
	q := c.q(ctx)
	open, err := q.OpenCallsOfPerson(ctx, userID)
	if err != nil {
		return fmt.Errorf("list the person's calls: %w", err)
	}
	if err := q.EmptyCallsOfPerson(ctx, userID); err != nil {
		return fmt.Errorf("empty the person's calls: %w", err)
	}
	for _, id := range open {
		if err := c.settled(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// settled tells connectors.CallSettled in ctx's transaction.
func (c changes) settled(ctx context.Context, id uuid.UUID) error {
	payload, err := connectors.CallSettledPayload(id)
	if err != nil {
		return fmt.Errorf("encode the call's end: %w", err)
	}
	return c.write(ctx, connectors.Event{Module: &connectors.ModuleEvent{Name: connectors.CallSettled, Payload: payload}}, nil)
}

// listed is list, empty rather than NULL.
func listed[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// valueOf is id, zero for NULL.
func valueOf(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.UUID{}
	}
	return *id
}
