// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// SandboxQueue enqueues, in a transaction of the store, the job of a run
// admission started and the job of an answer to resume once its run
// ended; internal/modules/assistant/internal/sandbox/jobs implements it.
type SandboxQueue interface {
	ResumeQueue
	EnqueueSandboxTx(ctx context.Context, tx pgx.Tx, runID uuid.UUID) error
}

// Sandboxes implements assistant.SandboxRuns on the schema assistant:
// the runs of scripts, admitted one admission at a time across processes
// (an advisory lock), each start enqueued in the transaction that made it.
type Sandboxes struct {
	db    *pgxbackend.Pool
	queue SandboxQueue
}

// NewSandboxes returns the store on db, enqueuing on queue.
func NewSandboxes(db *pgxbackend.Pool, queue SandboxQueue) *Sandboxes {
	return &Sandboxes{db: db, queue: queue}
}

var _ sandbox.SandboxRuns = (*Sandboxes)(nil)

// Queue implements assistant.SandboxRuns.
func (s *Sandboxes) Queue(
	ctx context.Context, c runs.Confirmation, run sandbox.SandboxRun, l sandbox.SandboxLimits, at time.Time,
) ([]sandbox.Placing, error) {
	kind := cmp.Or(run.Kind, sandbox.SandboxScript)
	// A browser run's steps are its arguments.
	args, err := json.Marshal(run.Args)
	if kind == sandbox.SandboxBrowser {
		args, err = json.Marshal(run.Steps)
	}
	if err != nil {
		return nil, fmt.Errorf("encode the arguments: %w", err)
	}
	var placings []sandbox.Placing
	err = s.db.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		if err := insertConfirmation(ctx, q, c); err != nil {
			return err
		}
		err := q.InsertSandboxRun(ctx, gen.InsertSandboxRunParams{
			ID: run.ID, ConfirmationID: c.ID, ReplyID: c.Job.ReplyID, CallID: run.CallID, SkillID: run.SkillID, Digest: run.Digest,
			Script: run.Script, Args: args, Network: run.Network, CpuMillis: safecast.IntToInt32(run.Resources.CPUMillis),
			MemoryMib: safecast.IntToInt32(run.Resources.MemoryMiB), TimeoutSeconds: safecast.Int64ToInt32(int64(run.Resources.Timeout / time.Second)),
			QueuedAt: at, Inputs: append([]uuid.UUID{}, run.Inputs...), ReadConfirmationID: nullable(run.ReadConfirmation), Kind: string(kind),
			Confirmed:   run.Confirmed, // never NULL
			OutputNames: append([]string{}, run.OutputNames...),
		})
		if err != nil {
			return err
		}
		placings, err = s.admit(ctx, l, at)
		return err
	})
	return placings, err
}

// Run implements assistant.SandboxRuns.
func (s *Sandboxes) Run(ctx context.Context, id uuid.UUID) (sandbox.SandboxRun, error) {
	row, err := s.q(ctx).SandboxRun(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return sandbox.SandboxRun{}, assistant.ErrNotFound
	}
	if err != nil {
		return sandbox.SandboxRun{}, err
	}
	return toSandboxRun(row)
}

// Result implements assistant.SandboxRuns.
func (s *Sandboxes) Result(ctx context.Context, replyID uuid.UUID, callID string) (sandbox.SandboxRun, error) {
	row, err := s.q(ctx).SandboxResult(ctx, gen.SandboxResultParams{ReplyID: replyID, CallID: callID})
	if errors.Is(err, pgx.ErrNoRows) {
		return sandbox.SandboxRun{}, assistant.ErrNotFound
	}
	if err != nil {
		return sandbox.SandboxRun{}, err
	}
	return toSandboxRun(gen.SandboxRunRow(row))
}

// Finish implements assistant.SandboxRuns.
func (s *Sandboxes) Finish(ctx context.Context, run sandbox.SandboxRun, l sandbox.SandboxLimits, at time.Time) ([]sandbox.Placing, error) {
	var placings []sandbox.Placing
	err := s.db.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		n, err := q.FinishSandboxRun(ctx, gen.FinishSandboxRunParams{
			ID: run.ID, State: string(run.State), ExitCode: pgtype.Int4{Int32: safecast.IntToInt32(run.ExitCode), Valid: true},
			Output: run.Output, Outputs: append([]uuid.UUID{}, run.Outputs...), At: at,
		})
		if err != nil || n == 0 {
			return err
		}
		// Its answer waits on the confirmation unless it expired meanwhile.
		decided, err := q.SettleSandboxConfirmation(ctx, gen.SettleSandboxConfirmationParams{ID: run.ConfirmationID, At: at})
		if err != nil {
			return err
		}
		if decided > 0 {
			if err := s.queue.ResumeTx(ctx, txOf(ctx), run.Job, run.ConfirmationID); err != nil {
				return err
			}
		}
		placings, err = s.admit(ctx, l, at)
		return err
	})
	return placings, err
}

// Cancel implements assistant.SandboxRuns.
func (s *Sandboxes) Cancel(ctx context.Context, replyID uuid.UUID, l sandbox.SandboxLimits, at time.Time) ([]sandbox.Placing, error) {
	var placings []sandbox.Placing
	err := s.db.InTx(ctx, func(ctx context.Context) error {
		if err := s.q(ctx).CancelReplySandboxRuns(ctx, gen.CancelReplySandboxRunsParams{ReplyID: replyID, At: at}); err != nil {
			return err
		}
		var err error
		placings, err = s.admit(ctx, l, at)
		return err
	})
	return placings, err
}

// Admit implements assistant.SandboxRuns.
func (s *Sandboxes) Admit(ctx context.Context, l sandbox.SandboxLimits, at time.Time) ([]sandbox.Placing, error) {
	var placings []sandbox.Placing
	err := s.db.InTx(ctx, func(ctx context.Context) error {
		var err error
		placings, err = s.admit(ctx, l, at)
		return err
	})
	return placings, err
}

// admit starts in ctx's transaction what fits, enqueuing each start's job, and stores
// the places that changed; it returns those changes, a start as place 0.
func (s *Sandboxes) admit(ctx context.Context, l sandbox.SandboxLimits, at time.Time) ([]sandbox.Placing, error) {
	q := s.q(ctx)
	if err := q.LockSandboxAdmission(ctx); err != nil {
		return nil, err
	}
	grace := int32((sandbox.SandboxSetup + time.Minute) / time.Second)
	if err := q.FailStuckSandboxRuns(ctx, gen.FailStuckSandboxRunsParams{At: at, GraceSeconds: grace}); err != nil {
		return nil, err
	}
	rows, err := q.OpenSandboxRuns(ctx)
	if err != nil {
		return nil, err
	}
	loads := make([]sandbox.SandboxLoad, len(rows))
	for i, r := range rows {
		loads[i] = sandbox.SandboxLoad{
			ID: r.ID, Running: r.State == string(sandbox.SandboxRunning), Network: r.Network, Slot: int(r.Slot.Int32),
			Person: r.RequestedBy, Channel: r.ChannelID, Template: r.SkillID,
			Resources: runs.Resources{CPUMillis: int(r.CpuMillis), MemoryMiB: int(r.MemoryMib)},
		}
	}
	admission := sandbox.Admit(loads, l)
	var placings []sandbox.Placing
	for _, r := range rows {
		placing := sandbox.Placing{RunID: r.ID, ReplyID: r.ReplyID, AssistantID: r.AssistantID}
		place, queued := admission.Places[r.ID]
		slot, starts := admission.Start[r.ID]
		switch {
		case queued && int(r.Place.Int32) != place:
			placing.Place = place
			err = q.PlaceSandboxRun(ctx, gen.PlaceSandboxRunParams{ID: r.ID, Place: pgtype.Int4{Int32: safecast.IntToInt32(place), Valid: true}})
		case starts:
			start := gen.StartSandboxRunParams{ID: r.ID, Slot: pgtype.Int4{Int32: safecast.IntToInt32(slot), Valid: true}, At: at}
			err = errors.Join(q.StartSandboxRun(ctx, start), s.queue.EnqueueSandboxTx(ctx, txOf(ctx), r.ID))
		default:
			continue
		}
		if err != nil {
			return nil, err
		}
		placings = append(placings, placing)
	}
	return placings, nil
}

func toSandboxRun(r gen.SandboxRunRow) (sandbox.SandboxRun, error) {
	var args []string
	var steps []runs.BrowserStep
	err := json.Unmarshal(r.Args, &args)
	if r.Kind == string(sandbox.SandboxBrowser) {
		args, err = nil, json.Unmarshal(r.Args, &steps)
	}
	if err != nil {
		return sandbox.SandboxRun{}, fmt.Errorf("sandbox run %s: %w", r.ID, err)
	}
	wake, err := wakeOf(r.Wake)
	if err != nil {
		return sandbox.SandboxRun{}, fmt.Errorf("sandbox run %s: %w", r.ID, err)
	}
	return sandbox.SandboxRun{
		ID: r.ID, ConfirmationID: r.ConfirmationID, CallID: r.CallID, SkillID: r.SkillID, Digest: r.Digest, Script: r.Script,
		Args: args, Network: r.Network, Slot: int(r.Slot.Int32), State: sandbox.SandboxState(r.State), ExitCode: int(r.ExitCode.Int32), Output: r.Output,
		Resources: runs.Resources{
			CPUMillis: int(r.CpuMillis), MemoryMiB: int(r.MemoryMib), Timeout: time.Duration(r.TimeoutSeconds) * time.Second,
		},
		QueuedAt: r.QueuedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt, Inputs: r.Inputs, ReadConfirmation: maybe.Value(r.ReadConfirmationID),
		Kind: sandbox.SandboxKind(r.Kind), Steps: steps, Confirmed: r.Confirmed, Outputs: r.Outputs, OutputNames: r.OutputNames,
		Job: chat.AnswerJob{
			ReplyID: r.ReplyID, MessageID: r.MessageID, ChannelID: r.ChannelID, ThreadRootID: maybe.Value(r.ThreadRootID),
			AssistantID: r.AssistantID, RequestedBy: r.RequestedBy, KeyID: maybe.Value(r.KeyID), Asked: chat.Asking(r.Asked), AgentDepth: int(r.AgentDepth), Wake: wake,
		},
	}, nil
}

// ScriptInputs tells the api whose file a running run may read
// (assistant.InputRuns) and which run gets a key (assistant.KeyRuns).
type ScriptInputs struct{ db *pgxbackend.Pool }

// NewScriptInputs reads runs as the api's login.
func NewScriptInputs(db *pgxbackend.Pool) *ScriptInputs { return &ScriptInputs{db: db} }

// InputOf returns who asked for the running run and in which channel, if
// file is one of its inputs; ErrNotFound otherwise.
func (s *ScriptInputs) InputOf(ctx context.Context, runID, file uuid.UUID) (sandbox.RunAsker, error) {
	row, err := s.q(ctx).SandboxInput(ctx, gen.SandboxInputParams{ID: runID, File: file})
	if errors.Is(err, pgx.ErrNoRows) {
		return sandbox.RunAsker{}, assistant.ErrNotFound
	}
	return sandbox.RunAsker{RequestedBy: row.RequestedBy, KeyID: maybe.Value(row.KeyID), ChannelID: row.ChannelID}, err
}

// RunOutputs tells the api which answer a running run attaches its files
// to (assistant.OutputRuns).
type RunOutputs struct{ db *pgxbackend.Pool }

// NewRunOutputs reads runs as the api's login.
func NewRunOutputs(db *pgxbackend.Pool) *RunOutputs { return &RunOutputs{db: db} }

// ClaimOutput counts file of the running run, within maxFiles, and
// returns its kind, answer and assistant; ErrNotFound for any other run,
// one past its files or a file it may not give.
func (b *RunOutputs) ClaimOutput(ctx context.Context, runID uuid.UUID, file sandbox.OutputFile, maxFiles int) (sandbox.OutputClaim, error) {
	claim := gen.ClaimRunOutputParams{ID: runID, Max: safecast.IntToInt32(maxFiles), Jpeg: file.JPEG, Name: file.Name}
	row, err := b.q(ctx).ClaimRunOutput(ctx, claim)
	if errors.Is(err, pgx.ErrNoRows) {
		return sandbox.OutputClaim{}, assistant.ErrNotFound
	}
	return sandbox.OutputClaim{Kind: sandbox.SandboxKind(row.Kind), ReplyID: row.ReplyID, AssistantID: row.AssistantID}, err
}

// KeyRun returns who asked for the running run that got their yes to read
// its channel, where, and its time; ErrNotFound for any other run.
func (s *ScriptInputs) KeyRun(ctx context.Context, runID uuid.UUID) (sandbox.KeyRun, error) {
	row, err := s.q(ctx).SandboxKeyRun(ctx, runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return sandbox.KeyRun{}, assistant.ErrNotFound
	}
	return sandbox.KeyRun{
		RequestedBy: row.RequestedBy, KeyID: maybe.Value(row.KeyID), ChannelID: row.ChannelID, Timeout: time.Duration(row.TimeoutSeconds) * time.Second,
	}, err
}
