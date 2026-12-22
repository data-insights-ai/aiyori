// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"encoding/json/v2"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
)

// follower follows a long job a connector made of a call (an MCP task)
// and returns what the model reads instead of the call's result.
type follower func(ctx context.Context, scope runs.RunScope, t connectors.Tool, task connectors.Task) (ToolOutput, error)

// resultFollowed is what the model reads of a call its server runs as a
// long job.
const resultFollowed = "The service runs this as a long job. " +
	"Its progress shows in this conversation, and its result is posted here when it is done; " +
	"tell the person so. Do not call it again."

// Follower is how j's run follows a long job, the server's status shown
// through the run's rules (chain, StatusShown); nil when the answerer
// keeps none: then a server is not offered to make one.
func (a *Kit) Follower(j chat.AnswerJob, chain runs.Chain) follower {
	if a.Later == nil || a.LongJobs == nil {
		return nil
	}
	return func(ctx context.Context, scope runs.RunScope, t connectors.Tool, task connectors.Task) (ToolOutput, error) {
		return a.followLongJob(ctx, j, chain, scope, t, task)
	}
}

// followLongJob opens the answer that shows the job in j's thread, keeps
// the job for the person who asked (tasks), with the scope of the run that
// started it (scope), and hands it to the queue. When it cannot be
// followed, the MCP task is canceled, so nothing runs that nobody sees.
func (a *Kit) followLongJob(
	ctx context.Context, j chat.AnswerJob, chain runs.Chain, scope runs.RunScope, t connectors.Tool, task connectors.Task,
) (ToolOutput, error) {
	status := ""
	if task.Message != "" {
		status = runs.StatusShown(chain, t.Name, task.Message)
	}
	reply, err := a.Chat.OpenTaskAnswer(ctx, j.ReplyID, j.ChannelID, j.ThreadRootID, j.RequestedBy)
	if err != nil {
		_ = a.Connectors.CancelTask(context.WithoutCancel(ctx), scope, t.ServerID, task.ID)
		return ToolOutput{}, laterError(err)
	}
	job, err := a.Later.FollowLongJob(ctx, tasks.NewLongJob{
		For: j.RequestedBy, KeyID: j.KeyID, ChannelID: j.ChannelID, ThreadRootID: j.ThreadRootID, Asked: j.Asked, ReplyID: reply.ID,
		ServerID: t.ServerID, Tool: t.Name, RemoteID: task.ID, Status: status, Guests: scope.Guests,
	})
	if err == nil {
		if err = a.LongJobs.EnqueueLongJob(ctx, job.ID, reply.ID, task.PollEvery); err != nil {
			_ = a.Later.EndLongJob(context.WithoutCancel(ctx), job.ID) // else the sweep ends it
		}
	}
	if err != nil {
		quiet := context.WithoutCancel(ctx)
		_ = a.Connectors.CancelTask(quiet, scope, t.ServerID, task.ID)
		_ = a.CloseQuietly(quiet, reply.ID, assistant.FailedAnswer(chat.ProblemFailed))
		return ToolOutput{}, laterError(err)
	}
	if status != "" {
		_ = a.Chat.WriteAnswer(ctx, reply.ID, status, chat.Answer{State: chat.AnswerWriting})
	}
	return Plain(resultFollowed), nil
}

// connectorScope is what a key needs for the run to call a connector's
// tool: to write for one that writes.
func connectorScope(writes bool) string {
	if writes {
		return identity.ScopeConnectorWrite
	}
	return identity.ScopeConnectorRead
}

// WithConnectors adds to tools every tool of the connectors of the run's
// scope the chain offers, each loaded on demand (Source), and their rules
// to c's system prompt. Each call is
// audited by the server and the connection it used. It returns the
// connectors the run misses (connectors.Offer.Missing); when none
// can be listed, the run answers without them, and one untitled missing
// connector carries the error for the log.
func WithConnectors(
	ctx context.Context, conns runs.Connectors, scope runs.RunScope, run ToolRun, c runs.Call,
) (runs.Call, []connectors.Missing) {
	if conns == nil {
		return c, nil
	}
	offer, err := conns.Tools(ctx, scope)
	if err != nil {
		return c, []connectors.Missing{{Err: err}}
	}
	list := slices.DeleteFunc(offer.Tools, func(t connectors.Tool) bool {
		_, taken := run.Tools[t.Name]
		return taken || !run.Chain.Offers(t.Name)
	})
	if len(list) == 0 {
		return c, offer.Missing
	}
	for _, t := range list {
		run.Tools[t.Name] = Tool{
			Spec:   runs.ToolSpec{Name: t.Name, Description: t.Description, Schema: t.Schema},
			Writes: t.Writes, ConfirmByDefault: t.Writes, Group: runs.GroupConnectors,
			Needs: connectorScope(t.Writes), From: connectorSource(t.Title),
			// A reading call sends its input out too: after a result (a mail,
			// a file, a page) the model read, which may steer it to pass that
			// on, the person says yes first.
			ConfirmAfterResult: true,
			Prepare: func(_ context.Context, call *runs.ToolCall) (ToolArgs, error) {
				return ToolArgs{input: call.Input, Targets: []string{"connectors/" + t.Server + "/" + t.Remote}, Guards: connectorGuards(t)}, nil
			},
			Run: func(ctx context.Context, p ToolArgs) (ToolOutput, error) {
				return callConnector(ctx, conns, scope, run, t, p.input)
			},
		}
	}
	c.System += runs.ConnectorRules
	return c, offer.Missing
}

// callConnector calls t and records the call by its server, tool and
// the connection whose credentials it used, never its input or result.
func callConnector(
	ctx context.Context, conns runs.Connectors, scope runs.RunScope, run ToolRun, t connectors.Tool, input map[string]any,
) (ToolOutput, error) {
	res, err := conns.Call(ctx, scope, t, input, run.Follow != nil)
	outcome := audit.OutcomeSuccess
	if err != nil || res.IsError {
		outcome = audit.OutcomeFailure
	}
	run.Audit.Record(ctx, audit.Entry{
		Action: audit.ConnectorCalled, Target: "connector-servers/" + t.ServerID.String(), Actor: run.AssistantID, Outcome: outcome,
		Details: map[string]string{
			"requestedBy": run.RequestedBy.String(), audit.Run: run.RunID.String(), "channel": run.ChannelID.String(), "trigger": string(run.Trigger),
			"payer": string(run.Payer), "server": t.Server, "tool": t.Remote, "side": res.Side, "connection": res.ConnectionID.String(),
		},
	})
	if err != nil {
		return ToolOutput{}, runs.ErrConnector
	}
	if res.Task != nil && run.Follow != nil {
		return run.Follow(ctx, scope, t, *res.Task)
	}
	texts := res.Texts
	if len(res.UI) > 0 {
		texts = append(texts, formShown(ctx, run, res.UI))
	}
	return ToolOutput{Texts: texts, Encode: func(texts []string) (string, error) {
		out, err := json.Marshal(map[string]any{"connector": t.Server, "isError": res.IsError, "content": texts})
		return string(out), err
	}}, nil
}

// formShown shows a connector's A2UI form where the run can, and says
// what became of it, as one more text of the result.
func formShown(ctx context.Context, run ToolRun, ui []byte) string {
	if run.Show == nil {
		return "The connector offered a form, which cannot be shown here."
	}
	return run.Show(ctx, ui)
}

// connectorGuards are the guarded actions a connector's tool is: one its
// server declares destructive deletes for good (docs/explanation/trust-rules.md).
func connectorGuards(t connectors.Tool) []string {
	if t.Destructive {
		return []string{string(module.GuardDelete)}
	}
	return nil
}
