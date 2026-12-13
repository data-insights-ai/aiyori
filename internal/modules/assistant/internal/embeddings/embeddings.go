// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package embeddings embeds for the workspace search: the work role's
// Service embeds the queued messages and the questions, and the api's
// Search relays a person's question to it and searches with the vector
// (docs/adr/0013-egress.md).
package embeddings

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"math"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// embedPage is how many queued messages a pass of the index reads at once.
const embedPage = 32

// noHourlyLimit starts a run that no hourly limit holds: an embedding
// of messages, and a search that is part of a run.
const noHourlyLimit = math.MaxInt32

// Service embeds in the work role, which alone calls the providers
// (docs/adr/0013-egress.md): the queued messages for the workspace
// search (Index), and the questions to it (Question). Each call is a run
// of its own (TriggerEmbed, TriggerSearch), paid by the key billing
// resolves for the embedding model's provider and settled after it.
type Service struct {
	settings SearchSettings
	embedder Embedder
	billing  runs.Billing
	runs     runs.Runs
	models   assistant.Models
	index    Index
	accounts assistant.Accounts
	relay    QueryRelay
	wait     time.Duration
	limits   runs.Limits
	batch    int
	now      func() time.Time
	log      *slog.Logger
}

// Ports are the ports a Workspace works on.
type Ports struct {
	Settings SearchSettings
	Embedder Embedder
	Billing  runs.Billing
	Runs     runs.Runs
	Models   assistant.Models
	Index    Index
	// Accounts names the owner of an assistant whose messages are
	// embedded: its owner's side pays for them.
	Accounts assistant.Accounts
	// Relay brings the questions of searches through the API and takes
	// their vectors back, kept for Wait (DefaultSearchWait when 0); nil
	// answers none.
	Relay QueryRelay
	Wait  time.Duration
	// Batch is how many messages a pass embeds at most; DefaultEmbedBatch
	// when 0.
	Batch int
	Log   *slog.Logger
	// Now is the clock, time.Now when nil.
	Now func() time.Time
}

// NewService returns the workspace on its ports within limits.
func NewService(p Ports, limits runs.Limits) *Service {
	w := &Service{
		settings: p.Settings, embedder: p.Embedder, billing: p.Billing, runs: p.Runs, models: p.Models, index: p.Index,
		accounts: p.Accounts, relay: p.Relay, wait: cmp.Or(p.Wait, DefaultSearchWait), limits: limits, batch: p.Batch, now: p.Now, log: assistant.LogOr(p.Log),
	}
	if w.batch <= 0 {
		w.batch = DefaultEmbedBatch
	}
	if w.now == nil {
		w.now = time.Now
	}
	return w
}

// Question embeds q's text with the organization's model as a run of
// its own. problem says why there is no vector: the search is off,
// billing refused (no run then), the person searched too often this
// hour, or the call failed.
func (w *Service) Question(ctx context.Context, q Question) ([]float32, SearchModel, chat.AnswerProblem, error) {
	m, err := w.settings.CurrentSearchModel(ctx)
	if err != nil {
		return nil, SearchModel{}, "", err
	}
	if !m.On() {
		return nil, m, ProblemSearchOff, nil
	}
	model, _ := w.models.Catalog().Embedder(m.Provider, m.Model)
	at := w.now()
	charge, problem, err := w.billing.Charge(ctx, runs.Bill{
		Trigger: q.Trigger, ChannelID: q.ChannelID, Direct: q.Direct, PersonID: q.PersonID, Provider: m.Provider, Priced: model.Priced, At: at,
	})
	if err != nil || problem != "" {
		return nil, m, problem, err
	}
	run := runs.Run{
		ID: uuid.NewV7(), AssistantID: q.AssistantID, ChannelID: q.ChannelID, RequestedBy: q.PersonID,
		Trigger: runs.TriggerSearch, Payer: charge.Payer, Provider: m.Provider, StartedAt: at,
	}
	perHour := noHourlyLimit
	if q.Hourly {
		perHour = w.limits.SearchesPerHour
	}
	started, err := w.runs.StartRun(ctx, run, perHour)
	if err != nil || !started {
		return nil, m, cond(err == nil, chat.ProblemRateLimited, ""), err
	}
	vectors, problem := w.embed(ctx, run, charge, m, model, []string{q.Text})
	if problem != "" {
		return nil, m, problem, nil
	}
	return vectors[0], m, "", nil
}

// embed calls the model within RunTimeout, records the run with what it
// used and settles that on the key that paid.
func (w *Service) embed(
	ctx context.Context, run runs.Run, charge runs.Charge, m SearchModel, model assistant.Model, texts []string,
) ([][]float32, chat.AnswerProblem) {
	callCtx, cancel := context.WithTimeout(ctx, w.limits.RunTimeout)
	defer cancel()
	for i, t := range texts {
		texts[i] = runs.Cut(t, embedRunes(model.ContextWindow))
	}
	vectors, usage, err := w.embedder.Embed(callCtx, EmbedCall{Provider: m.Provider, Model: m.Model, Secret: charge.Secret, Inputs: texts})
	if err == nil && len(vectors) != len(texts) {
		err = errors.New("assistant: the embedding model answered for other inputs")
	}
	end := w.now()
	run.State, run.Usage, run.FinishedAt, run.KeyID, run.KeyScope = chat.AnswerDone, usage, &end, charge.KeyID, charge.KeyScope
	if err != nil {
		run.State, run.Problem = chat.AnswerFailed, assistant.ProblemOf(callCtx, err)
	}
	if ferr := w.runs.FinishRun(context.WithoutCancel(ctx), run); ferr != nil {
		w.log.LogAttrs(ctx, slog.LevelError, "finish an embedding run", slog.String("run", run.ID.String()), slog.Any("error", ferr))
	}
	if usage.CostUSD > 0 {
		w.billing.Settle(context.WithoutCancel(ctx), charge, usage.CostUSD)
	}
	if err != nil {
		w.log.LogAttrs(ctx, slog.LevelWarn, "embed", slog.String("run", run.ID.String()), slog.Any("error", err))
		return nil, run.Problem
	}
	return vectors, ""
}

// embedRunes is how much of a text an embedding model of window tokens
// reads, at three characters a token as the estimates count; 8192
// tokens for a model of unknown window.
func embedRunes(window int) int {
	if window <= 0 {
		window = 8192
	}
	return 3 * window
}

func cond[T any](ok bool, yes, no T) T {
	if ok {
		return yes
	}
	return no
}

// Index embeds the queued messages, newest first, at most the batch in
// one pass: per channel and author, one call paid as a mention there by
// the author's side (an assistant's messages by its owner's, an
// organization assistant's by the organization), the texts read through
// chat's body reader. A pair whose payer refuses or whose call fails is
// skipped for the rest of the pass and tried again in the next; a call
// that fails ends the pass, so a failing provider costs one run a pass.
// Nothing is embedded while the search is off. It returns how many messages it
// took from the queue.
func (w *Service) Index(ctx context.Context) (int, error) {
	m, err := w.settings.CurrentSearchModel(ctx)
	if err != nil || !m.On() {
		return 0, err
	}
	model, _ := w.models.Catalog().Embedder(m.Provider, m.Model)
	var skip []search.Pair
	taken := 0
	for taken < w.batch {
		queued, err := w.index.QueuedEmbeddings(ctx, skip, min(embedPage, w.batch-taken))
		if err != nil || len(queued) == 0 {
			return taken, err
		}
		taken += len(queued)
		groups, order, empty := pairs(queued)
		if err := w.index.DropQueued(ctx, empty); err != nil {
			return taken, err
		}
		for _, p := range order {
			ok, err := w.embedPair(ctx, m, model, p, groups[p])
			if errors.Is(err, errCallFailed) {
				return taken, nil
			}
			if err != nil {
				return taken, err
			}
			if !ok {
				skip = append(skip, p)
			}
		}
	}
	return taken, nil
}

// pairs groups queued messages by channel and author, in the order they
// came, and sets apart those without text, which need no vector.
func pairs(queued []search.Queued) (map[search.Pair][]search.Queued, []search.Pair, []search.Queued) {
	groups := map[search.Pair][]search.Queued{}
	var order []search.Pair
	var empty []search.Queued
	for _, q := range queued {
		if q.Version == 0 {
			empty = append(empty, q)
			continue
		}
		p := search.Pair{ChannelID: q.ChannelID, AuthorID: q.AuthorID}
		if _, seen := groups[p]; !seen {
			order = append(order, p)
		}
		groups[p] = append(groups[p], q)
	}
	return groups, order, empty
}

// errCallFailed ends a pass of the index: the provider failed a call.
var errCallFailed = errors.New("assistant: the embedding call failed")

// embedPair embeds one pair's messages; false when its payer refused or
// its channel is encrypted, so the pass skips it, and errCallFailed when
// the call failed.
func (w *Service) embedPair(ctx context.Context, m SearchModel, model assistant.Model, p search.Pair, queued []search.Queued) (bool, error) {
	ids := make([]uuid.UUID, len(queued))
	for i, q := range queued {
		ids[i] = q.MessageID
	}
	texts, err := w.index.Bodies(ctx, p.ChannelID, ids)
	if errors.Is(err, chat.ErrEncrypted) || errors.Is(err, chat.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	queued = slices.DeleteFunc(slices.Clone(queued), func(q search.Queued) bool { return texts[q.MessageID] == "" })
	if len(queued) == 0 {
		return true, nil
	}
	bill, err := w.payerOf(ctx, queued[0], m, model)
	if err != nil {
		return false, err
	}
	charge, problem, err := w.billing.Charge(ctx, bill)
	if err != nil || problem != "" {
		return false, err
	}
	run := runs.Run{
		ID: uuid.NewV7(), ChannelID: p.ChannelID, RequestedBy: bill.PersonID, Trigger: runs.TriggerEmbed, Payer: charge.Payer,
		Provider: m.Provider, StartedAt: bill.At,
	}
	if _, err := w.runs.StartRun(ctx, run, noHourlyLimit); err != nil {
		return false, err
	}
	inputs := make([]string, len(queued))
	for i, q := range queued {
		inputs[i] = texts[q.MessageID]
	}
	vectors, problem := w.embed(ctx, run, charge, m, model, inputs)
	if problem != "" {
		return false, errCallFailed
	}
	es := make([]search.Embedding, len(queued))
	for i, q := range queued {
		es[i] = search.Embedding{Queued: q, Model: m.Ref(), Vector: vectors[i]}
	}
	// The model may have changed during the call (a reset queued every
	// message again): the store keeps only vectors of the current one.
	now, err := w.settings.CurrentSearchModel(ctx)
	if err != nil {
		return false, err
	}
	return true, w.index.SaveEmbeddings(ctx, es, cond(now.On(), now.Ref(), ""))
}

// payerOf is the bill of a pair's messages: a mention in their channel,
// for their author; an assistant's messages for its owner, an
// organization assistant's for the organization.
func (w *Service) payerOf(ctx context.Context, q search.Queued, m SearchModel, model assistant.Model) (runs.Bill, error) {
	b := runs.Bill{
		Trigger: runs.TriggerEmbed, ChannelID: q.ChannelID, Direct: q.Direct, PersonID: q.AuthorID, Provider: m.Provider,
		Priced: model.Priced, At: w.now(),
	}
	if q.AuthorKind != identity.KindAssistant {
		return b, nil
	}
	account, err := w.accounts.AssistantAccount(ctx, q.AuthorID)
	switch {
	case errors.Is(err, identity.ErrNotFound):
		return b, nil
	case err != nil:
		return runs.Bill{}, err
	case account.OwnerID != nil:
		b.PersonID = *account.OwnerID
	default:
		b.Organization = true
	}
	return b, nil
}
