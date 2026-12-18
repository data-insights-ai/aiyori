// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"log/slog"

	"github.com/data-insights-ai/aiyori/docs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/handbook"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools/searching"

	searchjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings/jobs"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	assistantredis "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/redis"
)

// searchWorkers is how many questions of the workspace search the work
// role embeds at once, on a queue of their own.
const searchWorkers = 4

// newWorkspace embeds in the work role: the queued messages of the
// workspace search and the questions serve relays through Redis, each a
// run paid as billing resolves it.
func newWorkspace(pool *pgxbackend.Pool, redis goredis.Cmdable, cfg aiConfig, chats chatParts, identities module.Accounts,
	bills *billing.Service, logger *slog.Logger,
) *embeddings.Service {
	return embeddings.NewService(embeddings.Ports{
		Settings: bills, Embedder: cfg.provider, Billing: bills, Runs: cfg.runs, Models: cfg.provider,
		Index: chats, Accounts: identities, Relay: assistantredis.NewQuestions(redis, assistantredis.QuestionPrefix),
		Wait: cfg.searchWait, Batch: cfg.embedBatch, Log: logger,
	}, cfg.limits)
}

// addWorkspace embeds the relayed questions on their own queue and the
// queued messages every searchjobs.IndexEvery.
func addWorkspace(r *periodic.Registry, ws *embeddings.Service) {
	r.Queue(searchjobs.SearchQueueName, searchWorkers)
	periodic.AddWorker(r, searchjobs.NewQuestionWorker(ws))
	r.Every(searchjobs.IndexName, searchjobs.IndexEvery, func(ctx context.Context) error {
		_, err := ws.Index(ctx)
		return err
	})
}

// workspaceSearch is serve's search of the workspace (searchWorkspace):
// it relays the question to the work role through Redis and the job
// queue and searches chat with its vector.
func workspaceSearch(redis goredis.Cmdable, cfg aiConfig, bills *billing.Service, chats chatParts, queue *jobQueue) *embeddings.Search {
	return embeddings.NewSearch(bills, chats, assistantredis.NewQuestions(redis, assistantredis.QuestionPrefix), queue, cfg.searchWait)
}

// questions is the workspace as the runs' port, nil without one: a nil
// *embeddings.Service would not be a nil interface.
func questions(ws *embeddings.Service) searching.Questions {
	if ws == nil {
		return nil
	}
	return ws
}

// newHandbook is the search of the handbook (searchHandbook,
// search_handbook) on the binary's copy of it (package docs).
func newHandbook() (*handbook.Service, error) {
	return handbook.NewService(docs.Handbook)
}
