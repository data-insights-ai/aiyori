// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectorstest

import (
	"context"
	"errors"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// TaskStatus implements connectors.Remote: Task as it is now.
func (r *Remote) TaskStatus(_ context.Context, e connectors.Endpoint, id string) (connectors.RemoteTask, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.TaskCalls = append(r.TaskCalls, "get "+id+" "+e.Token)
	if r.Task == nil || r.Task.ID != id {
		return connectors.RemoteTask{}, errNoTask
	}
	return *r.Task, r.Err
}

// TaskResult implements connectors.Remote: Result, once Task completed.
func (r *Remote) TaskResult(_ context.Context, _ connectors.Endpoint, id string) (connectors.RemoteResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.TaskCalls = append(r.TaskCalls, "result "+id)
	if r.Task == nil || r.Task.ID != id {
		return connectors.RemoteResult{}, errNoTask
	}
	return r.Result, r.Err
}

// CancelTask implements connectors.Remote.
func (r *Remote) CancelTask(_ context.Context, _ connectors.Endpoint, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.TaskCalls = append(r.TaskCalls, "cancel "+id)
	if r.Task != nil && r.Task.ID == id {
		r.Task.Status = "cancelled" //nolint:misspell // the MCP wire value
	}
	return r.Err
}

// SetTask replaces the server's task, as the server moves it on.
func (r *Remote) SetTask(t connectors.RemoteTask) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Task = &t
}

// TasksAsked returns what was asked of the server's task, in order.
func (r *Remote) TasksAsked() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.TaskCalls)
}

// errNoTask is the server's answer for a task it does not know.
var errNoTask = errors.New("no such task")
