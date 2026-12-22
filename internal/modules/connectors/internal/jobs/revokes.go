// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// RevokeKind is the River kind of the revocation of a deleted remote
// connection's tokens: the api enqueues it, the work role, which alone
// opens the tokens (docs/explanation/assistants.md#who-pays), revokes them.
const RevokeKind = "connectors.revoke"

// revokeArgs are the deleted connection as far as opening and revoking
// its tokens needs it: its seal's binding, the client and endpoint, and
// the tokens, still sealed to the work role.
type revokeArgs struct {
	ID       uuid.UUID       `json:"id"`
	ServerID uuid.UUID       `json:"serverId"`
	Side     connectors.Side `json:"side"`
	OwnerID  uuid.UUID       `json:"ownerId"`
	Account  string          `json:"account,omitempty"`
	// Subject lets the work role leave a grant another connection holds.
	Subject string         `json:"subject,omitempty"`
	App     connectors.App `json:"app"`
	// Issuer to Resource are in the seal's binding: a job that names
	// others than the connection had does not open (docs/explanation/assistants.md#who-pays).
	Issuer             string `json:"issuer"`
	TokenEndpoint      string `json:"tokenEndpoint"`
	ClientID           string `json:"clientId"`
	RevocationEndpoint string `json:"revocationEndpoint"`
	Resource           string `json:"resource"`
	Sealed             []byte `json:"sealed"`
}

// Kind implements river.JobArgs.
func (revokeArgs) Kind() string { return RevokeKind }

// InsertOpts implements river.JobArgsWithInsertOpts: a revocation is
// tried a few times; the tokens end on their own after that.
func (revokeArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueName, MaxAttempts: MaxAttempts}
}

func (a revokeArgs) connection() connectors.Connection {
	return connectors.Connection{
		ID: a.ID, ServerID: a.ServerID, Side: a.Side, OwnerID: a.OwnerID, Account: a.Account, Subject: a.Subject, App: a.App,
		Issuer: a.Issuer, TokenEndpoint: a.TokenEndpoint, ClientID: a.ClientID, RevocationEndpoint: a.RevocationEndpoint,
		Resource: a.Resource, Sealed: a.Sealed,
	}
}

// EnqueueRevoke implements connectors.Queue.
func (q *Queue) EnqueueRevoke(ctx context.Context, c connectors.Connection) error {
	if q.client == nil {
		return errors.New("connectors/jobs: the queue has no client yet")
	}
	if _, err := q.client.Insert(ctx, revokeArgsOf(c), nil); err != nil {
		return fmt.Errorf("insert revoke job: %w", err)
	}
	return nil
}

// Revoker is what the worker needs of connectors.Runtime.
type Revoker interface {
	Revoke(ctx context.Context, c connectors.Connection) error
}

// revokeTimeout bounds one revocation at an authorization server.
const revokeTimeout = 30 * time.Second

// RevokeWorker works revoke jobs.
type RevokeWorker struct {
	river.WorkerDefaults[revokeArgs]
	revoker Revoker
}

// NewRevokeWorker returns the worker of revoke jobs.
func NewRevokeWorker(revoker Revoker) *RevokeWorker { return &RevokeWorker{revoker: revoker} }

// Work implements river.Worker.
func (w *RevokeWorker) Work(ctx context.Context, job *river.Job[revokeArgs]) error {
	return w.revoker.Revoke(ctx, job.Args.connection())
}

// Timeout implements river.Worker.
func (w *RevokeWorker) Timeout(*river.Job[revokeArgs]) time.Duration { return revokeTimeout }

func revokeArgsOf(c connectors.Connection) revokeArgs {
	return revokeArgs{
		ID: c.ID, ServerID: c.ServerID, Side: c.Side, OwnerID: c.OwnerID, Account: c.Account, Subject: c.Subject, App: c.App,
		Issuer: c.Issuer, TokenEndpoint: c.TokenEndpoint, ClientID: c.ClientID, RevocationEndpoint: c.RevocationEndpoint,
		Resource: c.Resource, Sealed: c.Sealed,
	}
}
