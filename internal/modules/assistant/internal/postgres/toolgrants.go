// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

func grantParams(runID uuid.UUID, g runs.ToolGrant, at time.Time) gen.PutToolGrantParams {
	return gen.PutToolGrantParams{
		RunID: runID, RequestedBy: g.RequestedBy, AssistantID: g.AssistantID, ChannelID: nullable(g.ChannelID),
		Contexts: []string{string(g.Place)}, DraftContexts: nonNil(g.DraftContexts), MessageID: nullable(g.MessageID),
		KeyID: nullable(g.KeyID), Woken: g.Woken, WokenFrom: nullable(g.WokenFrom), PersonSet: g.PersonSet, CreatedAt: at, ExpiresAt: g.ExpiresAt,
		WorkflowID: nullable(g.WorkflowID), RunDepth: pgtype.Int4{Int32: safecast.IntToInt32(g.RunDepth), Valid: g.WorkflowID != uuid.UUID{}},
	}
}

// placeOf is the place a grant's contexts record. Only an exact
// {answers} or {command} is private, and an exact {upkeep} answers
// nowhere; anything else, an empty list too, is a mention's, whose answer
// the api holds for its person (and refuses without its asking message): a
// grant read wrong never posts what the person's own data said.
func placeOf(contexts []string) runs.GrantPlace {
	switch {
	case slices.Equal(contexts, []string{string(runs.PlaceAnswers)}):
		return runs.PlaceAnswers
	case slices.Equal(contexts, []string{string(runs.PlaceCommand)}):
		return runs.PlaceCommand
	case slices.Equal(contexts, []string{string(runs.PlaceUpkeep)}):
		return runs.PlaceUpkeep
	}
	return runs.PlaceMentions
}

// ExtendToolGrantTx lets the run's grant last until at, in ctx's transaction: a resumed
// answer's, as a person decided its confirmation.
func (s *Store) ExtendToolGrantTx(ctx context.Context, runID uuid.UUID, at time.Time) error {
	return s.q(ctx).ExtendToolGrant(ctx, gen.ExtendToolGrantParams{RunID: runID, ExpiresAt: at})
}

// PutToolGrantTx writes the grant of the run runID in ctx's transaction: the api's, as it
// queues an answer job (the job's run starts in the work role).
func (s *Store) PutToolGrantTx(ctx context.Context, runID uuid.UUID, g runs.ToolGrant, at time.Time) error {
	return s.q(ctx).PutToolGrant(ctx, grantParams(runID, g, at))
}

// ToolGrant is the run's grant; ErrNotFound for a run without one.
func (s *Store) ToolGrant(ctx context.Context, runID uuid.UUID) (runs.ToolGrant, error) {
	row, err := s.q(ctx).ToolGrant(ctx, runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return runs.ToolGrant{}, assistant.ErrNotFound
	}
	if err != nil {
		return runs.ToolGrant{}, err
	}
	g := runs.ToolGrant{
		RequestedBy: row.RequestedBy, AssistantID: row.AssistantID,
		ChannelID: maybe.Value(row.ChannelID), Place: placeOf(row.Contexts),
		DraftContexts: row.DraftContexts, MessageID: maybe.Value(row.MessageID), Woken: row.Woken, ExpiresAt: row.ExpiresAt,
		WokenFrom: maybe.Value(row.WokenFrom), PersonSet: row.PersonSet,
		WorkflowID: maybe.Value(row.WorkflowID), RunDepth: int(row.RunDepth.Int32),
	}
	if row.KeyID != nil {
		g.KeyID = *row.KeyID
	}
	return g, nil
}

// WakeGrantTx is the grant the run woken for the task itemID may have,
// in ctx's transaction, false for none: as the task's person and assistant, when the
// person set it themself, or when the run that set it had a grant of the
// api for the same person and assistant (and channel, for a follow-up),
// with that grant's key and its place (none for the person's own task,
// which answers in their direct conversation). The work role writes tasks, never grants, so a task it writes for
// anyone else gets no grant.
func (s *Store) WakeGrantTx(ctx context.Context, itemID uuid.UUID) (runs.ToolGrant, bool, error) {
	row, err := s.q(ctx).WakeGrant(ctx, itemID)
	if errors.Is(err, pgx.ErrNoRows) {
		return runs.ToolGrant{}, false, nil
	}
	if err != nil {
		return runs.ToolGrant{}, false, err
	}
	g := runs.ToolGrant{RequestedBy: row.UserID, AssistantID: row.AssistantID, Woken: true, WokenFrom: maybe.Value(row.SetByRun), PersonSet: row.PersonSet}
	switch {
	case row.PersonSet:
		g.KeyID = maybe.Value(row.KeyID)
	case row.GrantRequestedBy != nil && *row.GrantRequestedBy == row.UserID && row.GrantAssistantID != nil && *row.GrantAssistantID == row.AssistantID &&
		(row.ChannelID == nil || maybe.Value(row.GrantChannelID) == *row.ChannelID):
		g.KeyID, g.Place = maybe.Value(row.GrantKeyID), placeOf(row.GrantContexts)
		g.WorkflowID, g.RunDepth = maybe.Value(row.GrantWorkflowID), int(row.GrantRunDepth.Int32)
	default:
		return runs.ToolGrant{}, false, nil
	}
	return g, true, nil
}
