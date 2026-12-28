// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package workspace is the workspace workflows' part of the service
// (docs/explanation/workflows.md, "A label as a place"): admins write them, their place is a
// label of chat's, and each run belongs to one channel with it. They have
// no owner: each acts as its own account, made as it is created, which
// joins a channel its label is on, so it acts only where a channel's
// owners let the workspace's workflows in by putting the label on. The
// service asks it through its port workflows.Workspaces; the engine's
// side is internal/runs.
package workspace

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/labels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// Store is what the part keeps through the module's store.
type Store interface {
	// Labeled returns the workspace workflows of the labels as they stand
	// in channelID.
	Labeled(ctx context.Context, labelIDs []uuid.UUID, channelID uuid.UUID) ([]workflows.Workflow, error)
	Insert(ctx context.Context, w workflows.Workflow, limit int, ev workflows.Event) error
	Update(ctx context.Context, w, read workflows.Workflow, newVersion bool, by uuid.UUID, ev workflows.Event) error
	// Resume ends the workflow's pause in every channel.
	Resume(ctx context.Context, workflowID uuid.UUID, at time.Time, ev workflows.Event) error
	RetireAccount(ctx context.Context, accountID, workflowID uuid.UUID) error
	// Commanded returns the enabled workflows with the command.
	Commanded(ctx context.Context, command string) ([]workflows.Workflow, error)
}

// Labels are chat's labels as the part reads them.
type Labels interface {
	// Label is one label, for whoever is signed in but a guest.
	Label(ctx context.Context, labelID uuid.UUID) (labels.Label, error)
	// OfChannel are a channel's labels, for whoever reads it.
	OfChannel(ctx context.Context, channelID uuid.UUID) ([]labels.Label, error)
	// Places are the channels a label is on that may be a place, checking
	// no caller: the engine's alone.
	Places(ctx context.Context, labelID uuid.UUID) ([]uuid.UUID, error)
}

// Accounts makes a workflow's own account.
type Accounts interface {
	CreateWorkflowAccount(ctx context.Context, displayName string) (identity.User, error)
}

// Ports are what the part needs; Now defaults to time.Now.
type Ports struct {
	Store    Store
	Labels   Labels
	Accounts Accounts
	Now      func() time.Time
}

// Part answers the service's workflows.Workspaces.
type Part struct{ p Ports }

var _ workflows.Workspaces = (*Part)(nil)

// New returns the part on p.
func New(p Ports) *Part {
	if p.Now == nil {
		p.Now = time.Now
	}
	return &Part{p: p}
}

// Brought implements workflows.Workspaces: none in a direct, encrypted or
// archived conversation, which is never a place (as chat's Places).
func (w *Part) Brought(ctx context.Context, c chat.ChannelView) ([]workflows.Workflow, error) {
	if c.Kind == chat.KindDirect || c.Encrypted || c.Archived() {
		return nil, nil
	}
	ls, err := w.p.Labels.OfChannel(ctx, c.ID)
	if chat.Unreadable(err) {
		return nil, nil
	}
	if err != nil || len(ls) == 0 {
		return nil, err
	}
	ids := make([]uuid.UUID, len(ls))
	for i, l := range ls {
		ids[i] = l.ID
	}
	return w.p.Store.Labeled(ctx, ids, c.ID)
}

// Check implements workflows.Workspaces: a label of the workspace, no
// channel of its own, and no place, since every step acts in the run's
// channel (a reference the engine produced, such as {{trigger.place}},
// is that channel). The channel a run belongs to pays each assistant
// step (docs/explanation/workflows.md, "Billing").
func (w *Part) Check(ctx context.Context, r workflows.Request, checked definition.Checked) ([]workflows.Problem, []workflows.Payer, error) {
	var out []workflows.Problem
	if r.ChannelID != (uuid.UUID{}) {
		out = append(out, definition.NewProblem("/channelId", definition.CodeScopeField, definition.Params{"scope": workflows.ScopeChannel}))
	}
	known, err := w.known(ctx, r.LabelID)
	if err != nil {
		return nil, nil, err
	}
	// A command that works in every channel needs no label to bring it.
	if !known && (r.LabelID != (uuid.UUID{}) || !checked.Everywhere) {
		out = append(out, definition.NewProblem("/labelId", definition.CodeLabel, nil))
	}
	for _, n := range checked.Places {
		out = append(out, definition.NewProblem("/definition"+n.Path, definition.CodeWorkspacePlace, nil))
	}
	for _, e := range checked.Examples {
		if e.Type == definition.FieldPlace {
			out = append(out, definition.NewProblem("/definition"+e.Path, definition.CodeWorkspacePlace, nil))
		}
	}
	payers := make([]workflows.Payer, 0, len(checked.AgentSteps))
	for _, st := range checked.AgentSteps {
		payers = append(payers, workflows.Payer{StepID: st.ID, Side: workflows.SideChannel, LabelID: r.LabelID})
	}
	return out, payers, nil
}

// known reports whether labelID is a label of the workspace.
func (w *Part) known(ctx context.Context, labelID uuid.UUID) (bool, error) {
	if labelID == (uuid.UUID{}) {
		return false, nil
	}
	_, err := w.p.Labels.Label(ctx, labelID)
	if chat.Unreadable(err) {
		return false, nil
	}
	return err == nil, err
}

// Insert implements workflows.Workspaces: the workflow gets its own
// account, made now by the admin, as it has no owner who would make it
// at its first post. An account whose workflow is not stored goes to
// retirement.
func (w *Part) Insert(ctx context.Context, wf workflows.Workflow, limit int) (workflows.Workflow, error) {
	made, err := w.p.Accounts.CreateWorkflowAccount(ctx, workflows.AccountName(wf.Name))
	if err != nil {
		return workflows.Workflow{}, err
	}
	wf.AccountID = made.ID
	ev, err := w.EventOf(ctx, wf)
	if err == nil {
		err = w.p.Store.Insert(ctx, wf, limit, ev)
	}
	if err != nil {
		return workflows.Workflow{}, errors.Join(err, w.p.Store.RetireAccount(ctx, made.ID, wf.ID))
	}
	return wf, nil
}

// Save implements workflows.Workspaces: enabling it, also while it is
// enabled, resumes it in every channel it paused in.
func (w *Part) Save(ctx context.Context, next, read workflows.Workflow, newVersion bool, by uuid.UUID, resume bool) error {
	ev, err := w.EventOf(ctx, next)
	if err != nil {
		return err
	}
	ev.Commands = workflows.HasCommand(read, next)
	ev.Enables = newVersion || resume
	if err := w.p.Store.Update(ctx, next, read, newVersion, by, ev); err != nil {
		return err
	}
	if !resume {
		return nil
	}
	// Each channel it resumed in hears of it, and the menus with its
	// command, which comes back there only now.
	return w.p.Store.Resume(ctx, read.ID, next.UpdatedAt, workflows.Event{WorkflowID: read.ID, Commands: workflows.HasCommand(next)})
}

// EventOf implements workflows.Workspaces: the change reaches every
// channel the workflow's label is on, and the menus with its command.
func (w *Part) EventOf(ctx context.Context, wf workflows.Workflow) (workflows.Event, error) {
	places, err := w.p.Labels.Places(ctx, wf.LabelID)
	return workflows.Event{WorkflowID: wf.ID, Labeled: places, Commands: workflows.HasCommand(wf)}, err
}

// TakenIn implements workflows.Workspaces: the channels its label is on,
// read as the engine places it, with an enabled workflow of their own
// with wf's command.
func (w *Part) TakenIn(ctx context.Context, wf workflows.Workflow) ([]uuid.UUID, error) {
	places, err := w.p.Labels.Places(ctx, wf.LabelID)
	if err != nil {
		return nil, err
	}
	own, err := w.p.Store.Commanded(ctx, wf.Command())
	if err != nil {
		return nil, err
	}
	var taken []uuid.UUID
	for _, o := range own {
		if !o.Workspace() && slices.Contains(places, o.ChannelID) && !slices.Contains(taken, o.ChannelID) {
			taken = append(taken, o.ChannelID)
		}
	}
	return taken, nil
}
