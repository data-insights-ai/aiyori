// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package upkeep keeps a channel's record and document up to date
// (docs/explanation/documents-and-polls.md, "Upkeep"): Starter starts a run
// in the api when the channel's built-in workflow says so (module.Upkeep),
// Keeper does it in the work role. The run reads the channel, writes
// through its tools and a digest, and posts nothing.
package upkeep

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/reading"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
)

// digestRoot stands for a thread in the key of a channel's digest, which
// is kept as the summaries are: with the messages it was written from, so
// it goes when one of them is changed, deleted or expired. No message has
// this id.
var digestRoot = uuid.MustParse("6f0d9a52-5f4e-4c0b-9d0e-3b1a7c2e8d41")

func digestKey(assistantID, channelID uuid.UUID) summaries.SummaryKey {
	return summaries.SummaryKey{AssistantID: assistantID, ChannelID: channelID, ThreadRootID: digestRoot}
}

// Job is what the work role is told of a run besides its record.
type Job struct {
	RunID      uuid.UUID
	DocumentID uuid.UUID
	Since      time.Time
}

// Queue hands a started run to the work role; one it has already is left.
type Queue interface {
	EnqueueUpkeep(ctx context.Context, j Job) error
}

// Runs are the runs as an upkeep needs them; Run is ErrNotFound for none.
type Runs interface {
	runs.Runs
	Run(ctx context.Context, id uuid.UUID) (runs.Run, error)
}

// Grants read what the api granted a run.
type Grants interface {
	ToolGrant(ctx context.Context, runID uuid.UUID) (runs.ToolGrant, error)
}

// Digests keep the channels' digests.
type Digests interface {
	Summary(ctx context.Context, key summaries.SummaryKey) (summaries.Summary, bool, error)
	SaveSummary(ctx context.Context, s summaries.Summary, after uuid.UUID) (bool, error)
	DropSummary(ctx context.Context, key summaries.SummaryKey) error
}

// StartPorts are the ports a Starter works on.
type StartPorts struct {
	Settings interface {
		Settings(ctx context.Context, assistantID uuid.UUID) (assistant.Settings, error)
	}
	Models  assistant.Models
	Billing runs.Checker
	Runs    Runs
	Grants  Grants
	Digests Digests
	// Chat reads as who asks for a digest.
	Chat  reading.ByID
	Queue Queue
	// Now is the clock, time.Now when nil; tests set it.
	Now func() time.Time
}

// Starter starts, ends and tells of upkeep runs in the api.
type Starter struct {
	p      StartPorts
	limits runs.Limits
}

var _ module.Upkeep = (*Starter)(nil)

// NewStarter returns the starter on its ports within limits.
func NewStarter(p StartPorts, limits runs.Limits) *Starter {
	if p.Now == nil {
		p.Now = time.Now
	}
	return &Starter{p: p, limits: limits}
}

// KeepUp implements module.Upkeep: the channel side pays, as for any step
// of a channel's workflow, and the run counts in the channel's runs of the
// hour and in its owner's. What billing or the hour refuses starts nothing
// and records none.
func (s *Starter) KeepUp(ctx context.Context, u module.UpkeepRun) (chat.Answer, error) {
	switch r, err := s.p.Runs.Run(ctx, u.ID); {
	case err == nil && r.State == chat.AnswerWriting:
		// Started before; a job lost since then is handed over again.
		return s.enqueue(ctx, u)
	case err == nil:
		return chat.Answer{State: r.State, Problem: r.Problem}, nil
	case !errors.Is(err, assistant.ErrNotFound):
		return chat.Answer{}, err
	}
	settings, err := s.p.Settings.Settings(ctx, u.AssistantID)
	if errors.Is(err, assistant.ErrNotFound) {
		return assistant.FailedAnswer(chat.ProblemNoAccess), nil
	}
	if err != nil {
		return chat.Answer{}, err
	}
	now := s.p.Now()
	paid, problem, err := s.p.Billing.Check(ctx, billOf(s.p.Models, settings, u.ChannelID, u.For, now))
	if err != nil {
		return chat.Answer{}, err
	}
	if problem != "" {
		return assistant.FailedAnswer(problem), nil
	}
	started, err := s.p.Runs.StartRun(ctx, runs.Run{
		ID: u.ID, AssistantID: u.AssistantID, ChannelID: u.ChannelID, RequestedBy: u.For,
		Trigger: runs.TriggerWorkflow, WorkflowRunID: u.WorkflowRunID, BilledChannelID: u.ChannelID, PersonPerHour: s.limits.PerPersonPerHour,
		Payer: paid.Payer, KeyID: paid.KeyID, KeyScope: paid.KeyScope, Provider: settings.Provider,
		State: chat.AnswerWriting, StartedAt: now,
		ToolGrant: &runs.ToolGrant{
			RequestedBy: u.For, AssistantID: u.AssistantID, ChannelID: u.ChannelID, Place: runs.PlaceUpkeep,
			WorkflowID: u.WorkflowID, RunDepth: u.RunDepth, ExpiresAt: now.Add(s.limits.StaleAnswerAfter),
		},
	}, s.limits.EventRuleRunsPerHour)
	if err != nil {
		return chat.Answer{}, err
	}
	if !started {
		return assistant.FailedAnswer(chat.ProblemRateLimited), nil
	}
	return s.enqueue(ctx, u)
}

// enqueue hands the started run u to the work role, with the channel
// document, which is created only now that the run may start.
func (s *Starter) enqueue(ctx context.Context, u module.UpkeepRun) (chat.Answer, error) {
	job := Job{RunID: u.ID, Since: u.Since}
	if u.Document != nil {
		id, err := u.Document(ctx)
		if err != nil {
			return chat.Answer{}, err
		}
		job.DocumentID = id
	}
	return chat.Answer{State: chat.AnswerWriting}, s.p.Queue.EnqueueUpkeep(ctx, job)
}

// billOf is what an upkeep of the channel for its workflow's owner costs
// whom.
func billOf(models assistant.Models, settings assistant.Settings, channelID, owner uuid.UUID, at time.Time) runs.Bill {
	model, _ := models.Catalog().Model(settings.Provider, settings.Model)
	return runs.Bill{
		Trigger: runs.TriggerWorkflow, ChannelID: channelID, PersonID: owner, Provider: settings.Provider, Priced: model.Priced, At: at,
	}
}

// EndUpkeep implements module.Upkeep: only a run the api granted as an
// upkeep is ended; its worker stops at its next write.
func (s *Starter) EndUpkeep(ctx context.Context, id uuid.UUID) error {
	g, err := s.p.Grants.ToolGrant(ctx, id)
	if errors.Is(err, assistant.ErrNotFound) || err == nil && g.Place != runs.PlaceUpkeep {
		return nil
	}
	if err != nil {
		return err
	}
	return s.p.Runs.EndRun(ctx, runs.Run{ID: id, State: chat.AnswerFailed, Problem: chat.ProblemCanceled, FinishedAt: new(s.p.Now())})
}

// ChannelDigest implements module.Upkeep. A legal hold keeps the digest
// when a message it was written from is deleted or edited, so whoever
// reads it gets it only while the messages are as they were.
func (s *Starter) ChannelDigest(ctx context.Context, assistantID, channelID uuid.UUID) (module.ChannelDigest, bool, error) {
	d, found, err := s.p.Digests.Summary(ctx, digestKey(assistantID, channelID))
	if err != nil || !found {
		return module.ChannelDigest{}, false, err
	}
	unchanged := func(m chat.MessageView) bool { return m.EditedAt == nil || !m.EditedAt.After(d.UpdatedAt) }
	if len(reading.Gone(ctx, s.p.Chat, d.Messages, unchanged)) > 0 {
		return module.ChannelDigest{}, false, nil
	}
	return module.ChannelDigest{Text: d.Text, WrittenAt: d.UpdatedAt}, true, nil
}
