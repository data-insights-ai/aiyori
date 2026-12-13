// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package wire

import (
	"log/slog"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	answerjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/answering/jobs"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/clients/llm"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/commands"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// What the integration tests of package wire_test reach. They are
// external because they migrate a database with internal/app/testdb,
// which imports the module list and so this package.

// JobQueue is every part's job queue on one River client.
type JobQueue = jobQueue

// NewJobQueue returns a JobQueue without its client.
func NewJobQueue() *JobQueue { return newJobQueue() }

// CommandAnswerUpdated is the event a command's answer is told by.
const CommandAnswerUpdated = commandAnswerUpdated

// Answering is the work role's answering as buildWork registers it.
type Answering struct {
	// Sweep closes the answers left without a job.
	Sweep *answerjobs.Sweeper
}

// WorkPorts are what the work role answers with.
type WorkPorts struct {
	Pool     *pgxbackend.Pool
	Events   *outbox.Writer
	Provider *llm.Provider
	Limits   runs.Limits
	Fallback *billing.Fallback
	Queue    *JobQueue
	Chats    *chat.Service
	// Parts are chat's parts on Chats.
	Parts    module.ChatParts
	People   module.Accounts
	Billing  *billing.Service
	Commands *commands.CommandWorker
}

// RegisterAnswering registers the answers, commands and sweeps on r, two
// runs at once, without sandboxes, connectors or the schedule.
func RegisterAnswering(r *periodic.Registry, p WorkPorts) Answering {
	cfg := aiConfig{provider: p.Provider, limits: p.Limits, maxRuns: 2, fallback: p.Fallback, runs: workRuns(p.Pool, p.Events, p.People, slog.Default())}
	answerer := newAnswerer(p.Pool, p.Events, cfg, chatsWith(p.Chats, p.Parts), p.People, p.Billing, nil, nil, nil, sandboxConfig{}, laterPorts{}, nil)
	return Answering{Sweep: registerAnswering(r, p.Pool, cfg, p.Queue, answerer, p.Commands, nil, p.Parts.Answers).sweep}
}

// NewCommandLive tells a command's caller of its answer through events.
func NewCommandLive(db *pgxbackend.Pool, events *outbox.Writer) commands.Live {
	return newCommandLive(db, events)
}
