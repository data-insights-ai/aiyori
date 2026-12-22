// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"context"
	"log/slog"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/reading"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools/searching"
)

// compose compacts m into limit tokens with the payer's key, builds the
// call with the run's tools and streams it; the compaction is paid with
// the answer, and one that failed is recorded on the run.
func (a *Answerer) compose(
	ctx context.Context, j chat.AnswerJob, run runs.Run, s assistant.Settings,
	charge runs.Charge, m reading.Material, limit int, resume *resumption,
) RunOutcome {
	limit -= m.Remembered.Tokens()
	// The people part is reserved for what was read, before the turns are
	// bounded to the rest.
	listed := m.People.PeopleTokens(m.Turns, m.Parts(), limit/runs.PeopleShare)
	limit -= listed
	org, err := a.turn.Store.OrganizationInstructions(ctx)
	if err != nil {
		return again(err)
	}
	trigger, _ := runs.TriggerOf(j)
	system := runs.System(m.Name, runs.Instructions{Organization: org, Owner: s.Instructions}, trigger)
	call := runs.Call{Provider: s.Provider, Model: s.Model, Secret: charge.Secret, System: system, MaxTokens: a.limits.MaxOutputTokens}
	// Before compaction folds them: what others wrote taints the run.
	foreign := others{names: m.Foreign(j.RequestedBy), read: m.Read()}
	m, folded, err := a.reader.Compact(ctx, j, call, m, limit)
	if err != nil {
		out := Failed(assistant.ProblemOf(ctx, err))
		out.Usage, out.compactionFailed = folded.Usage, folded.Failed
		return out
	}
	call.Messages, call.Cache = m.Parts(), runs.CacheFor(m.Turns)
	call.Messages = append(call.Messages, m.People.PeopleOf(m.Turns, call.Messages, listed)...)
	call, chain, offered, err := a.tools.toolsOf(ctx, j, run, s, call, m.People)
	if err != nil {
		out := again(err)
		out.Usage, out.compactionFailed = folded.Usage, folded.Failed
		return out
	}
	run.Usage = run.Usage.Plus(folded.Usage) // kept with its rounds
	say := a.mentioning(ctx, j, m.People)
	out := a.stream(ctx, j, run, call, chain, offered, resume, say, foreign, m.Instructed())
	// Citing changes the text, and so what is code in it: the mentions are
	// read last, in the text that is stored.
	asker, keyed, err := runs.AskerOf(ctx, a.turn.Callers, j)
	if err != nil {
		// A key that cannot be rebuilt now reaches nothing: no link stays.
		asker, keyed = identity.Principal{Channels: []uuid.UUID{}}, true
	}
	text, err := searching.Cited(identity.WithPrincipal(ctx, searcher(j, asker, keyed)), a.tools.Search, run.ChannelID, out.Text)
	if err != nil {
		// The answer is written and paid for: another run would pay for it
		// again to keep its links, so it goes out without them.
		a.log.LogAttrs(ctx, slog.LevelWarn, "an answer without its links", slog.String("run", run.ID.String()), slog.Any("error", err))
	}
	out.Text = say(text)
	out.Usage, out.compactionFailed = folded.Usage.Plus(out.Usage), folded.Failed
	return out
}
