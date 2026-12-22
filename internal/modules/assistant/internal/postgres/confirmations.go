// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Ask implements assistant.Confirmations.
func (h *Hooks) Ask(ctx context.Context, c runs.Confirmation) error {
	return h.db.InTx(ctx, func(ctx context.Context) error {
		if err := insertConfirmation(ctx, h.q(ctx), c); err != nil {
			return err
		}
		return h.tell(ctx, c.Kind, c.Job.RequestedBy, c.ID)
	})
}

// insertConfirmation stores c as pending in place of a pending one of
// the same reply.
func insertConfirmation(ctx context.Context, q *gen.Queries, c runs.Confirmation) error {
	call, err := json.Marshal(c.Call)
	if err != nil {
		return fmt.Errorf("encode the call: %w", err)
	}
	turns, err := json.Marshal(c.Turns)
	if err != nil {
		return fmt.Errorf("encode the turns: %w", err)
	}
	wake, err := wakeJSON(c.Job.Wake)
	if err != nil {
		return err
	}
	ask, err := json.Marshal(c.Ask)
	if err != nil {
		return fmt.Errorf("encode the ask: %w", err)
	}
	if err := q.SupersedeConfirmations(ctx, gen.SupersedeConfirmationsParams{ReplyID: c.Job.ReplyID, At: c.CreatedAt}); err != nil {
		return err
	}
	j := c.Job
	return q.InsertConfirmation(ctx, gen.InsertConfirmationParams{
		ID: c.ID, ReplyID: j.ReplyID, MessageID: j.MessageID, ChannelID: j.ChannelID, ThreadRootID: nullable(j.ThreadRootID),
		AssistantID: j.AssistantID, RequestedBy: j.RequestedBy, Asked: string(j.Asked), Call: call, Turns: turns, Target: c.Target,
		HookID: c.HookID, CreatedAt: c.CreatedAt, ExpiresAt: c.ExpiresAt, Kind: string(c.Kind), ReadsChannel: c.ReadsChannel,
		AgentDepth: safecast.IntToInt16(j.AgentDepth),
		Wake:       wake, KeyID: nullable(j.KeyID),
		Ask: ask,
	})
}

// Latest implements assistant.Confirmations.
func (h *Hooks) Latest(ctx context.Context, replyID uuid.UUID) (runs.Confirmation, error) {
	row, err := h.q(ctx).LatestConfirmation(ctx, replyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return runs.Confirmation{}, assistant.ErrNotFound
	}
	if err != nil {
		return runs.Confirmation{}, err
	}
	return toConfirmation(row)
}

// Expire implements assistant.Confirmations.
func (h *Hooks) Expire(ctx context.Context, id uuid.UUID, at time.Time) (bool, error) {
	expired := false
	err := h.db.InTx(ctx, func(ctx context.Context) error {
		q := h.q(ctx)
		row, err := q.Confirmation(ctx, id)
		if err != nil {
			return err
		}
		n, err := q.ExpireConfirmation(ctx, gen.ExpireConfirmationParams{ID: id, At: at})
		if err != nil || n == 0 {
			return err
		}
		expired = true
		// A script still queued for the answer never starts.
		if err := q.CancelSandboxRun(ctx, gen.CancelSandboxRunParams{ConfirmationID: id, At: at}); err != nil {
			return err
		}
		return h.tell(ctx, runs.ConfirmationKind(row.Kind), row.RequestedBy, id)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return expired, err
}

// Expired implements assistant.Confirmations.
func (h *Hooks) Expired(ctx context.Context, t time.Time, limit int) ([]runs.Confirmation, error) {
	rows, err := h.q(ctx).ExpiredConfirmations(ctx, gen.ExpiredConfirmationsParams{At: t, Limit: count(limit)})
	if err != nil {
		return nil, err
	}
	return toConfirmations(rows)
}

// Prune implements assistant.Confirmations.
func (h *Hooks) Prune(ctx context.Context, before, decidedBefore time.Time) error {
	if err := h.q(ctx).PruneConfirmations(ctx, before); err != nil {
		return err
	}
	if err := h.q(ctx).DropDecidedTurns(ctx, decidedBefore); err != nil {
		return err
	}
	return h.q(ctx).DropSandboxOutput(ctx, decidedBefore)
}

// Decide implements hooks.Store.
func (h *Hooks) Decide(ctx context.Context, c runs.Confirmation, state runs.ConfirmationState, readGranted bool, at time.Time) (bool, error) {
	if h.queue == nil {
		return false, errors.New("assistant/postgres: deciding needs a queue")
	}
	call, err := json.Marshal(c.Call)
	if err != nil {
		return false, err
	}
	var by *uuid.UUID
	if state == runs.ConfirmationConfirmed {
		by = &c.Job.RequestedBy
	}
	decided := false
	err = h.db.InTx(ctx, func(ctx context.Context) error {
		n, err := h.q(ctx).DecideConfirmation(ctx, gen.DecideConfirmationParams{
			ID: c.ID, State: string(state), At: at, ReadGranted: readGranted, Answer: c.Answer, Call: call, ConfirmedBy: by,
			ReplyID: c.Job.ReplyID, ChannelID: c.Job.ChannelID, RequestedBy: c.Job.RequestedBy, CreatedAt: c.CreatedAt,
		})
		if err != nil || n == 0 {
			return err
		}
		decided = true
		if err := h.queue.ResumeTx(ctx, txOf(ctx), c.Job, c.ID); err != nil {
			return err
		}
		return h.tell(ctx, c.Kind, c.Job.RequestedBy, c.ID)
	})
	return decided, err
}

// tell writes the event that a person's confirmation changed; the browser
// refetches their confirmations. A wait for a sandbox is none of theirs
// to decide: its answer's own events show it.
func (h *Hooks) tell(ctx context.Context, kind runs.ConfirmationKind, personID, id uuid.UUID) error {
	if kind == runs.ConfirmationSandbox {
		return nil
	}
	payload, err := json.Marshal(map[string]string{"type": runs.ConfirmationUpdated, "proposalId": id.String()}, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	return h.events.Write(ctx, outbox.Live(identity.UserTopic(personID), runs.ConfirmationUpdated, payload))
}

func toConfirmations(rows []gen.AssistantConfirmation) ([]runs.Confirmation, error) {
	out := make([]runs.Confirmation, len(rows))
	for i, r := range rows {
		c, err := toConfirmation(r)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func toConfirmation(r gen.AssistantConfirmation) (runs.Confirmation, error) {
	var call runs.ToolCall
	if err := json.Unmarshal(r.Call, &call); err != nil {
		return runs.Confirmation{}, fmt.Errorf("confirmation %s: %w", r.ID, err)
	}
	var turns []runs.Turn
	if err := json.Unmarshal(r.Turns, &turns); err != nil {
		return runs.Confirmation{}, fmt.Errorf("confirmation %s: %w", r.ID, err)
	}
	wake, err := wakeOf(r.Wake)
	if err != nil {
		return runs.Confirmation{}, fmt.Errorf("confirmation %s: %w", r.ID, err)
	}
	var ask runs.Ask
	if err := json.Unmarshal(r.Ask, &ask); err != nil {
		return runs.Confirmation{}, fmt.Errorf("confirmation %s: %w", r.ID, err)
	}
	return runs.Confirmation{
		ID: r.ID, Kind: runs.ConfirmationKind(r.Kind), Call: call, Turns: turns, Target: r.Target, HookID: r.HookID, State: runs.ConfirmationState(r.State),
		Ask:          ask,
		ReadsChannel: r.ReadsChannel, ReadGranted: r.ReadGranted, Answer: r.Answer, ConfirmedBy: maybe.Value(r.ConfirmedBy),
		CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, DecidedAt: r.DecidedAt, ResumedBy: runs.Resumer(value0(r.ResumedBy)),
		Job: chat.AnswerJob{
			ReplyID: r.ReplyID, MessageID: r.MessageID, ChannelID: r.ChannelID, ThreadRootID: maybe.Value(r.ThreadRootID),
			AssistantID: r.AssistantID, RequestedBy: r.RequestedBy, KeyID: maybe.Value(r.KeyID), Asked: chat.Asking(r.Asked), AgentDepth: int(r.AgentDepth), Wake: wake,
		},
	}, nil
}

// ConfirmationsBy implements hooks.Store.
func (h *Hooks) ConfirmationsBy(ctx context.Context, personID uuid.UUID) ([]runs.Confirmation, error) {
	rows, err := h.q(ctx).ConfirmationsBy(ctx, personID)
	if err != nil {
		return nil, err
	}
	return toConfirmations(rows)
}

// ErasePerson implements hooks.Store.
func (h *Hooks) ErasePerson(ctx context.Context, personID uuid.UUID, t time.Time) error {
	return h.db.InTx(ctx, func(ctx context.Context) error {
		q := h.q(ctx)
		if err := q.DeletePersonHooks(ctx, personID); err != nil {
			return err
		}
		if err := q.DeleteProgressOf(ctx, personID); err != nil {
			return err
		}
		if err := q.DeleteDecidedConfirmationsBy(ctx, personID); err != nil {
			return err
		}
		return q.EndConfirmationsBy(ctx, gen.EndConfirmationsByParams{RequestedBy: personID, At: t})
	})
}

// Take implements assistant.Confirmations.
func (h *Hooks) Take(ctx context.Context, id uuid.UUID, by runs.Resumer, at time.Time) (bool, error) {
	n, err := h.q(ctx).TakeConfirmation(ctx, gen.TakeConfirmationParams{ID: id, At: at, ResumedBy: string(by)})
	return n == 1, err
}

func value0(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// wakeJSON is a woken run's wake as stored with its confirmation; nil
// for a run a message asked.
func wakeJSON(w *wakes.Wake) ([]byte, error) {
	if w == nil {
		return nil, nil
	}
	b, err := json.Marshal(w)
	if err != nil {
		return nil, fmt.Errorf("encode the wake: %w", err)
	}
	return b, nil
}

// wakeOf reads a stored wake back.
func wakeOf(b []byte) (*wakes.Wake, error) {
	if len(b) == 0 {
		return nil, nil
	}
	var w wakes.Wake
	if err := json.Unmarshal(b, &w); err != nil {
		return nil, fmt.Errorf("the wake: %w", err)
	}
	return &w, nil
}

// Spend implements hooks.Store.
func (h *Hooks) Spend(ctx context.Context, id uuid.UUID, at time.Time) (bool, error) {
	n, err := h.q(ctx).SpendConfirmation(ctx, gen.SpendConfirmationParams{ID: id, At: at})
	return n > 0, err
}
