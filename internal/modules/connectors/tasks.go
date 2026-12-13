// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"errors"
	"uuid"
)

// TaskStatus is a long job's status, signed
// in as Call signs in, again, so a connection removed since is not used.
func (r *Runtime) TaskStatus(ctx context.Context, s Run, serverID uuid.UUID, id string) (Task, error) {
	c, e, _, err := r.serverEndpoint(ctx, s, serverID)
	if err != nil {
		return Task{}, err
	}
	t, err := c.TaskStatus(ctx, e, id)
	return taskOf(t), err
}

// TaskResult is a finished long job's result, signed in as Call signs in.
func (r *Runtime) TaskResult(ctx context.Context, s Run, serverID uuid.UUID, id string) (Result, error) {
	c, e, conn, err := r.serverEndpoint(ctx, s, serverID)
	if err != nil {
		return Result{}, err
	}
	res, err := c.TaskResult(ctx, e, id)
	return connectorResult(res, conn), err
}

// CancelTask cancels a long job, signed in as Call signs in.
func (r *Runtime) CancelTask(ctx context.Context, s Run, serverID uuid.UUID, id string) error {
	c, e, _, err := r.serverEndpoint(ctx, s, serverID)
	if err != nil {
		return err
	}
	return c.CancelTask(ctx, e, id)
}

// errNoCaller is an outside agent while the runtime speaks no A2A.
var errNoCaller = errors.New("connectors: no client for the server's protocol")

func (r *Runtime) serverEndpoint(ctx context.Context, s Run, serverID uuid.UUID) (Caller, Endpoint, Connection, error) {
	srv, err := r.store.Server(ctx, serverID)
	if err != nil {
		return nil, Endpoint{}, Connection{}, err
	}
	c := r.caller(srv)
	if c == nil {
		return nil, Endpoint{}, Connection{}, errNoCaller
	}
	e, conn, err := r.endpoint(ctx, srv, s)
	return c, e, conn, err
}

// connectorResult is a remote result as a run reads it, with whose
// credentials it was got.
func connectorResult(res RemoteResult, conn Connection) Result {
	out := Result{Texts: res.Texts, IsError: res.IsError, UI: res.UI, ConnectionID: conn.ID, Side: string(conn.Side)}
	if res.Task != nil {
		out.Task = new(taskOf(*res.Task))
	}
	return out
}

func taskOf(t RemoteTask) Task {
	return Task(t)
}
