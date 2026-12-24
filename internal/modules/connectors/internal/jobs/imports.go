// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package jobs is the connectors module's adapter on River, for what the
// work role runs on the module's own queues: the import of a connector's
// skills (ImportWorker), the revocation of a deleted remote connection's
// tokens (RevokeWorker) and a workflow step's call of a remote server's
// tool (CallWorker), which Queue enqueues.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// QueueName is the River queue of imports, which the work role works one
// at a time: an import waits for no person.
const QueueName = "connectors"

// MaxAttempts is how often an import is tried when its server or the
// database fails; the last failure marks the import failed.
const MaxAttempts = 3

// ImportKind is the River kind of a connector's import of skills: serve
// enqueues it, the work role, which opens the connection's tokens, runs it.
const ImportKind = "connectors.import"

// importArgs names the connector and who asked, whose rights the import
// uses; never a token.
type importArgs struct {
	ConnectorID uuid.UUID `json:"connectorId" river:"unique"`
	RequestedBy uuid.UUID `json:"requestedBy"`
	KeyID       uuid.UUID `json:"keyId,omitzero"`
}

// Kind implements river.JobArgs.
func (importArgs) Kind() string { return ImportKind }

// open are the states of a job that waits or runs.
var open = []rivertype.JobState{
	rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning, rivertype.JobStateRetryable,
	rivertype.JobStateScheduled,
}

// InsertOpts implements river.JobArgsWithInsertOpts: one import of a
// connector waits or runs at a time; once it ended another may follow.
func (importArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueName, MaxAttempts: MaxAttempts, UniqueOpts: river.UniqueOpts{
		ByArgs: true, ByState: open,
	}}
}

// Queue enqueues the imports of connectors' skills, the revocations and the calls;
// the client is set once it is built (Use).
type Queue struct{ client *river.Client[pgx.Tx] }

// Use sets the client the queue inserts with.
func (q *Queue) Use(client *river.Client[pgx.Tx]) { q.client = client }

// EnqueueImport implements connectors.Queue.
func (q *Queue) EnqueueImport(ctx context.Context, connectorID, requestedBy, keyID uuid.UUID) error {
	if q.client == nil {
		return errors.New("connectors/jobs: the queue has no client yet")
	}
	if _, err := q.client.Insert(ctx, importArgs{ConnectorID: connectorID, RequestedBy: requestedBy, KeyID: keyID}, nil); err != nil {
		return fmt.Errorf("insert import job: %w", err)
	}
	return nil
}

// Importer is what the worker needs of importing.Importer.
type Importer interface {
	Import(ctx context.Context, connectorID, requestedBy, keyID uuid.UUID) error
	Abandon(ctx context.Context, connectorID uuid.UUID) error
	Timeout() time.Duration
}

// ImportWorker works import jobs; the last failed attempt marks the
// import failed.
type ImportWorker struct {
	river.WorkerDefaults[importArgs]
	importer Importer
}

// NewImportWorker returns the worker of import jobs.
func NewImportWorker(importer Importer) *ImportWorker { return &ImportWorker{importer: importer} }

// Work implements river.Worker.
func (w *ImportWorker) Work(ctx context.Context, job *river.Job[importArgs]) error {
	err := w.importer.Import(ctx, job.Args.ConnectorID, job.Args.RequestedBy, job.Args.KeyID)
	if err != nil && job.Attempt >= job.MaxAttempts {
		return errors.Join(err, w.importer.Abandon(context.WithoutCancel(ctx), job.Args.ConnectorID))
	}
	return err
}

// Timeout implements river.Worker.
func (w *ImportWorker) Timeout(*river.Job[importArgs]) time.Duration { return w.importer.Timeout() }
