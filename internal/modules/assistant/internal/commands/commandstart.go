// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package commands

import (
	"context"
	"errors"
	"log/slog"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// start stores the command's empty answer with its request, records its
// run under the person's hourly limit and hands it to the work role. A
// problem or an error means nothing runs: the answer is deleted again, and
// the caller gets the refusal, never an answer that stays writing.
func (c *Commands) start(ctx context.Context, r runs.Run, req assistant.CommandRequest) (string, error) {
	answer := assistant.CommandAnswer{ID: r.ID, AssistantID: r.AssistantID, OwnerID: r.RequestedBy, State: chat.AnswerWriting, Request: req}
	if err := c.answers.PutAnswer(ctx, answer); err != nil {
		return "", err
	}
	started, err := c.runs.StartRun(ctx, r, c.limits.PerPersonPerHour)
	if err != nil || !started {
		c.forget(ctx, r)
		return string(chat.ProblemRateLimited), err
	}
	if err := c.queue.EnqueueCommand(ctx, r.ID); err != nil {
		end := c.now()
		r.State, r.Problem, r.FinishedAt = chat.AnswerFailed, chat.ProblemFailed, &end
		c.forget(ctx, r)
		return "", errors.Join(err, c.runs.FinishRun(context.WithoutCancel(ctx), r))
	}
	return "", nil
}

// forget deletes the answer of a run that will not run. One that cannot
// be deleted expires unread: nothing names it to the caller.
func (c *Commands) forget(ctx context.Context, r runs.Run) {
	if err := c.answers.DeleteAnswer(context.WithoutCancel(ctx), r.ID); err != nil {
		c.log.LogAttrs(ctx, slog.LevelWarn, "delete a command's answer that does not run", slog.String("answer", r.ID.String()), slog.Any("error", err))
	}
}

// begin checks what it can of a command as the caller in sc and starts
// its run: the answer's id, or the problem why nothing runs.
func (c *Commands) begin(ctx context.Context, who identity.User, sc scope, people []identity.Person, req assistant.CommandRequest) (uuid.UUID, string, error) {
	p, problem := c.prepare(ctx, who, sc, people, c.billing.Check)
	if problem != "" {
		return uuid.UUID{}, problem, nil
	}
	r := runs.Run{
		ID: uuid.NewV7(), AssistantID: who.ID, ChannelID: sc.channel, RequestedBy: sc.caller,
		Trigger: runs.TriggerCommand, Payer: p.charge.Payer, State: chat.AnswerWriting, StartedAt: sc.at,
		Provider: p.call.Provider, KeyID: p.charge.KeyID, KeyScope: p.charge.KeyScope,
	}
	if usesModuleTools(req.Name) {
		// The api grants the run the modules' tools as it grants an
		// answer's, for the caller alone, whose private answer it is: none
		// is held. A revision's contexts are what it was asked to read.
		r.ToolGrant = &runs.ToolGrant{
			RequestedBy: sc.caller, AssistantID: who.ID, ChannelID: sc.channel,
			Place: runs.PlaceCommand, KeyID: req.KeyID, ExpiresAt: sc.at.Add(c.limits.StaleAnswerAfter),
		}
		for _, c := range req.Draft.Context {
			r.ToolGrant.DraftContexts = append(r.ToolGrant.DraftContexts, string(c))
		}
	}
	if problem, err := c.start(ctx, r, req); err != nil || problem != "" {
		return uuid.UUID{}, problem, err
	}
	return r.ID, "", nil
}
