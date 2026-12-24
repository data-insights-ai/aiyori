// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package upkeep

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/answering"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/reading"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/admission"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// Memory is the channel's record as an upkeep reads and keeps it.
type Memory interface {
	tools.Memory
	tools.Closer
}

// KeeperPorts are the ports a Keeper works on.
type KeeperPorts struct {
	Store   assistant.Store
	Runs    Runs
	Models  assistant.Models
	Billing runs.Billing
	Callers runs.Callers
	Writer  runs.Writer
	Chat    Reader
	People  runs.Directory
	Memory  Memory
	// ModuleTools reads and edits the channel's document in the api; nil
	// leaves the document alone.
	ModuleTools tools.ModuleTools
	Hooks       runs.Hooks
	Digests     Digests
	Audit       assistant.Audit
	// Slots bound the runs at once, shared with the answers.
	Slots *admission.Slots
	Log   *slog.Logger
	// Now is the clock, time.Now when nil; tests set it.
	Now func() time.Time
}

// Keeper does the upkeep runs in the work role, each once: it reads and
// writes as the assistant, held to the run's channel.
type Keeper struct {
	p      KeeperPorts
	limits runs.Limits
}

// NewKeeper returns the keeper on its ports within limits.
func NewKeeper(p KeeperPorts, limits runs.Limits) *Keeper {
	p.Slots, p.Log = admission.SlotsOr(p.Slots, limits), assistant.LogOr(p.Log)
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Audit == nil {
		p.Audit = assistant.NoAudit{}
	}
	if p.Hooks == nil {
		p.Hooks = runs.NoHooks{}
	}
	return &Keeper{p: p, limits: limits}
}

// Timeout is how long a job may take: the calls and the writes around them.
func (k *Keeper) Timeout() time.Duration { return k.limits.RunTimeout + time.Minute }

// Keep does the run j names, unless it ended. ErrBusy while the channel
// has too many runs going; any other error is the infrastructure's, and
// the job gives the run up (Abandon): a second attempt could propose
// twice, and the next upkeep reads the same messages again.
func (k *Keeper) Keep(ctx context.Context, j Job) error {
	r, open, err := k.open(ctx, j.RunID)
	if err != nil || !open {
		return err
	}
	release, ok, err := k.p.Slots.TryAcquire(ctx, r.ChannelID)
	if err != nil {
		return err
	}
	if !ok {
		return runs.ErrBusy
	}
	defer release()
	p, err := k.p.Callers.PrincipalOf(ctx, r.AssistantID, uuid.UUID{})
	if errors.Is(err, identity.ErrNotFound) || errors.Is(err, identity.ErrUnauthenticated) {
		return k.close(ctx, r, answering.Failed(chat.ProblemDisabled), runs.Charge{})
	}
	if err != nil {
		return err
	}
	p.Channels = []uuid.UUID{r.ChannelID}
	return k.keep(identity.WithPrincipal(ctx, p), r, j)
}

// open is the run while it is open.
func (k *Keeper) open(ctx context.Context, id uuid.UUID) (runs.Run, bool, error) {
	r, err := k.p.Runs.Run(ctx, id)
	if errors.Is(err, assistant.ErrNotFound) {
		return runs.Run{}, false, nil
	}
	return r, err == nil && r.State == chat.AnswerWriting, err
}

// keep reads, pays and works, as the assistant in ctx.
func (k *Keeper) keep(ctx context.Context, r runs.Run, j Job) error {
	now := k.p.Now()
	m, problem, err := k.read(ctx, r.ChannelID, j, now)
	if err != nil {
		return err
	}
	if problem != "" {
		return k.close(ctx, r, answering.Failed(problem), runs.Charge{})
	}
	if len(m.messages) == 0 {
		// Every message is gone meanwhile: nothing to keep up with.
		return k.close(ctx, r, answering.RunOutcome{Answer: chat.Answer{State: chat.AnswerDone}}, runs.Charge{})
	}
	settings, err := k.p.Store.Settings(ctx, r.AssistantID)
	if err != nil {
		return err
	}
	org, err := k.p.Store.OrganizationInstructions(ctx)
	if err != nil {
		return err
	}
	paid, problem, err := k.p.Billing.Charge(ctx, billOf(k.p.Models, settings, r.ChannelID, r.RequestedBy, r.StartedAt))
	if err != nil {
		return err
	}
	if problem != "" {
		return k.close(ctx, r, answering.Failed(problem), paid)
	}
	limit := reading.Budget(k.p.Models.Catalog(), k.limits, settings.Provider, settings.Model)
	name := m.people.People[r.AssistantID].DisplayName
	call, used := callOf(name, settings, org, j, m, limit, now)
	call.MaxTokens, call.Secret = k.limits.MaxOutputTokens, paid.Secret
	chain, err := k.p.Hooks.Chain(ctx, runs.RunScope{
		AssistantID: r.AssistantID, ChannelID: r.ChannelID, Limited: settings.Connectors.Limited, Connectors: settings.Connectors.Connectors,
	})
	if err != nil {
		return err
	}
	set := k.whileOpen(r.ID, k.tools(ctx, r, j, m, chain))
	call.Tools = tools.Offered(chain, "", set, false)
	r.AssistantVersion = settings.Version
	return k.work(ctx, r, call, chain, set, used, m.people, paid)
}

// read is what the run works on, or the problem why it may not read it.
func (k *Keeper) read(ctx context.Context, channelID uuid.UUID, j Job, now time.Time) (material, chat.AnswerProblem, error) {
	c, err := k.p.Chat.Channel(ctx, channelID)
	switch {
	case chat.Unreadable(err), err == nil && (c.Encrypted || c.Archived() || c.AssistantMode == chat.AssistantOff):
		return material{}, chat.ProblemNoAccess, nil
	case err != nil:
		return material{}, "", err
	}
	from := now.Add(-lookback)
	if since := newSince(j, now); since.Before(from) {
		from = since
	}
	var m material
	m.messages, err = conversation(ctx, k.p.Chat, channelID, from, max(k.limits.ContextMessages, 1))
	if chat.Unreadable(err) || errors.Is(err, chat.ErrEncrypted) {
		return material{}, chat.ProblemNoAccess, nil
	}
	if err != nil {
		return material{}, "", err
	}
	if m.entries, err = k.p.Memory.Remembered(ctx, channelID); err != nil {
		return material{}, "", fmt.Errorf("record: %w", err)
	}
	directory, err := k.p.People.Directory(ctx)
	if err != nil {
		return material{}, "", fmt.Errorf("directory: %w", err)
	}
	members, err := k.p.Chat.Members(ctx, channelID)
	if err != nil {
		return material{}, "", fmt.Errorf("members: %w", err)
	}
	m.people = runs.RosterOf(directory, channelID).WithMembers(members)
	return m, "", nil
}

// errEnded stops the calls of a run that ended meanwhile.
var errEnded = errors.New("assistant: the upkeep run has ended")

// work runs the rounds within RunTimeout, keeps the digest and closes the
// run.
func (k *Keeper) work(
	ctx context.Context, r runs.Run, call runs.Call, chain runs.Chain, set map[string]tools.Tool, used []runs.Line, people runs.Roster, paid runs.Charge,
) error {
	runCtx, cancel := context.WithTimeout(ctx, k.limits.RunTimeout)
	defer cancel()
	rs := &answering.Rounds{
		Writer: k.p.Writer, Limits: k.limits, Now: k.p.Now, Log: k.p.Audit, Logger: k.p.Log, Chain: chain, Tools: set,
		Run: r, Target: "channels/" + r.ChannelID.String(),
		Store: func(ctx context.Context, _ string) error {
			if _, open, err := k.open(ctx, r.ID); err == nil && !open {
				return errEnded
			}
			return nil
		},
		Cancel: cancel,
		// It works on a conversation of others alone.
		Foreign: []string{"conversation"}, Read: readBy(used),
	}
	st := rs.Start(call)
	end := rs.Loop(ctx, runCtx, st)
	ctx = context.WithoutCancel(ctx)
	// The digest is the last round's text: what the model wrote between
	// its calls is no part of it.
	out := answering.Done(people.Mentions(lastText(st), false), st.Usage)
	switch {
	case end.Refused != nil:
		out = answering.RunOutcome{Usage: st.Usage, Answer: answering.Failed(chat.ProblemFailed).Answer}
	case end.Failed != nil:
		out = answering.RunOutcome{Usage: st.Usage, Answer: answering.Failed(assistant.ProblemOf(runCtx, end.Failed)).Answer}
	}
	if out.Answer.State == chat.AnswerDone {
		if err := k.keepDigest(ctx, r, out.Text, used); err != nil {
			k.p.Log.LogAttrs(ctx, slog.LevelError, "keep a channel's digest", slog.String("run", r.ID.String()), slog.Any("error", err))
		}
	}
	return k.close(ctx, r, out, paid)
}

// readBy names the messages the model read, whose authors the record and
// the document look up again.
func readBy(used []runs.Line) []memory.Material {
	out := make([]memory.Material, len(used))
	for i, l := range used {
		out[i] = memory.Material{Origin: memory.Origin{Kind: memory.OriginMessage, ID: l.ID}}
	}
	return out
}

// keepDigest replaces the assistant's digest of the channel, and drops it
// when a message it was written from was deleted or edited meanwhile: the
// event of that change may have come before it was stored. A run ended
// meanwhile keeps none.
func (k *Keeper) keepDigest(ctx context.Context, r runs.Run, text string, used []runs.Line) error {
	if _, open, err := k.open(ctx, r.ID); err != nil || !open {
		return err
	}
	key := digestKey(r.AssistantID, r.ChannelID)
	before, _, err := k.p.Digests.Summary(ctx, key)
	if err != nil {
		return err
	}
	s := summaries.Summary{SummaryKey: key, Text: text, UpdatedAt: k.p.Now()}
	for _, l := range used {
		id, err := uuid.Parse(l.ID)
		if err != nil {
			return err
		}
		s.Messages, s.Through = append(s.Messages, id), id
	}
	s.OldestAt = used[0].At
	// Not saved is a run that was faster: its digest stays.
	saved, err := k.p.Digests.SaveSummary(ctx, s, before.Through)
	if err != nil || !saved || len(reading.Stale(ctx, k.p.Chat, used)) == 0 {
		return err
	}
	return k.p.Digests.DropSummary(ctx, key)
}

// Abandon ends the run of a job that will not run again as failed, and
// settles what it recorded.
func (k *Keeper) Abandon(ctx context.Context, id uuid.UUID) error {
	r, open, err := k.open(ctx, id)
	if err != nil || !open {
		return err
	}
	return k.close(ctx, r, answering.Failed(chat.ProblemFailed), runs.Charge{})
}

// close records how the run ended and settles what it cost. A run ended
// meanwhile (EndUpkeep) keeps its end and takes the cost.
func (k *Keeper) close(ctx context.Context, r runs.Run, out answering.RunOutcome, paid runs.Charge) error {
	end := k.p.Now()
	r.State, r.Problem, r.FinishedAt = out.Answer.State, out.Answer.Problem, &end
	if now, open, err := k.open(ctx, r.ID); err == nil && !open && now.ID == r.ID {
		r.State, r.Problem, r.FinishedAt = now.State, now.Problem, now.FinishedAt
	}
	r.Usage, r.KeyID, r.KeyScope = out.Usage, paid.KeyID, paid.KeyScope
	if out.Usage.CostUSD > 0 {
		k.p.Billing.Settle(ctx, paid, out.Usage.CostUSD)
	}
	k.p.Audit.Record(ctx, entryOf(r))
	return k.p.Runs.FinishRun(ctx, r)
}

// entryOf records an upkeep by its identifiers and how it ended.
func entryOf(r runs.Run) audit.Entry {
	outcome := audit.OutcomeSuccess
	if r.State != chat.AnswerDone {
		outcome = audit.OutcomeFailure
	}
	return audit.Entry{
		Action: audit.AssistantAnswered, Target: "channels/" + r.ChannelID.String(), Actor: r.AssistantID, Outcome: outcome,
		Details: map[string]string{
			"requestedBy": r.RequestedBy.String(), "channel": r.ChannelID.String(), "trigger": string(r.Trigger), "payer": string(r.Payer),
			audit.Run: r.ID.String(), "state": string(r.State), "problem": string(r.Problem),
		},
	}
}
