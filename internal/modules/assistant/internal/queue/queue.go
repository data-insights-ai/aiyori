// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package queue is the River client the assistant's parts share
// (docs/adr/0007-redis-and-postgres.md): each part's jobs adapter
// (answering/jobs, commands/jobs, tasks/jobs and the others) enqueues on
// it and asks it which of its jobs still run. The client is set once it
// is built, which needs the workers and so the services that enqueue.
package queue

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// Name is the River queue of answers, commands and long jobs; its
// worker count is how many runs go at once in all (AI_MAX_RUNS).
const Name = "assistant"

// MaxAttempts is how often a job is tried when the infrastructure fails
// (the database, say). A failed model call is no such failure: it closes
// its answer with its problem, and the job ends.
const MaxAttempts = 3

// SweepEvery is how often the parts' sweeps run.
const SweepEvery = time.Minute

var errNoClient = errors.New("queue: no River client yet")

// Client is the shared River client, set once (Use).
type Client struct{ client *river.Client[pgx.Tx] }

// Use sets the client the parts insert with.
func (c *Client) Use(client *river.Client[pgx.Tx]) { c.client = client }

// Insert inserts a job.
func (c *Client) Insert(ctx context.Context, args river.JobArgs, opts *river.InsertOpts) error {
	if c == nil || c.client == nil {
		return errNoClient
	}
	_, err := c.client.Insert(ctx, args, opts)
	return err
}

// InsertTx inserts a job in tx, so it runs only once tx commits.
func (c *Client) InsertTx(ctx context.Context, tx pgx.Tx, args river.JobArgs, opts *river.InsertOpts) error {
	if c == nil || c.client == nil {
		return errNoClient
	}
	_, err := c.client.InsertTx(ctx, tx, args, opts)
	return err
}

// liveStates are the states of a job that will still run.
var liveStates = []rivertype.JobState{
	rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRetryable,
	rivertype.JobStateRunning, rivertype.JobStateScheduled,
}

// LiveOf reports which of ids a job of kinds still works on or will, by the
// id each job's arguments name under key.
func (c *Client) LiveOf(ctx context.Context, kinds []string, key string, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	if c == nil || c.client == nil {
		return nil, errNoClient
	}
	raw := make([]string, len(ids))
	for i, id := range ids {
		raw[i] = id.String()
	}
	params := river.NewJobListParams().Kinds(kinds...).States(liveStates...).
		Where("args->>'"+key+"' = any(@ids::text[])", river.NamedArgs{"ids": raw}).First(len(ids))
	res, err := c.client.JobList(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list live jobs: %w", err)
	}
	live := make(map[uuid.UUID]bool, len(res.Jobs))
	for _, job := range res.Jobs {
		var args map[string]any
		if err := json.Unmarshal(job.EncodedArgs, &args); err != nil {
			return nil, fmt.Errorf("job %d: %w", job.ID, err)
		}
		s, _ := args[key].(string)
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, fmt.Errorf("job %d: %s: %w", job.ID, key, err)
		}
		live[id] = true
	}
	return live, nil
}
