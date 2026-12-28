// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package runs runs workflows (docs/explanation/workflows.md, "Durable state"): the triggers
// that start a run of a workflow's current version, the job that moves a
// run one step at a time on the version it started with, and the run
// history with its cancel and retry. Every step acts for the workflow's
// owner as they are at that moment: a step whose owner lost the rights it
// needs fails the run and pauses the workflow.
package runs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/history"
)

// Ports are what the service is built on.
type Ports struct {
	Store       workflows.Store
	Definitions Definitions
	Chat        Chat
	// Labels find a workspace workflow's channels; without them no
	// workspace workflow runs.
	Labels Labels
	// Calls send the call steps' requests and hand over the webhook
	// triggers' bodies (integrations).
	Calls Calls
	// Connectors make the connector steps' calls, and Trust says where a
	// standing yes lets one write.
	Connectors Connectors
	Trust      Trust
	// Public is the workspace's address, for links to a run.
	Public    *url.URL
	Accounts  Accounts
	Reminders Reminders
	Record    Record
	// Entries are the record the recordChanged trigger reads; without
	// them it starts nothing.
	Entries Entries
	// Documents are what its change documentUpdated reads and the document
	// steps write; without them it starts nothing and they fail.
	Documents Documents
	// Upkeep runs the built-in upkeep's step; without it that step fails.
	Upkeep module.Upkeep
	Audit  Audit
	Logger *slog.Logger
	Now    func() time.Time
	// Held reads the legal holds, which keep run data past its retention;
	// without it no data expires.
	Held workflows.Holds
	// DataSets are what the dataset steps fill; without them such a step
	// fails.
	DataSets DataSets
	// Costs tells the runs' history what agent steps cost; without it
	// (no assistant module) a run costs nothing.
	Costs history.Costs
	// OutsideAgents are the calls the agent steps make of agents that run
	// outside; without them (tests) such a step fails.
	OutsideAgents OutsideAgents
	// Invocations log the commands that work everywhere; without them
	// (tests) none is logged or limited.
	Invocations Invocations
}

// Service runs workflows.
type Service struct {
	// Reading the runs is the history's.
	*history.Service
	p Ports
	m workflows.Metrics
}

// NewService returns the service on p; Now defaults to time.Now, Logger
// to slog's default.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Logger == nil {
		p.Logger = slog.Default()
	}
	if p.Calls == nil {
		p.Calls = noCalls{}
	}
	if p.OutsideAgents == nil {
		p.OutsideAgents = noOutsideAgents{}
	}
	if p.Invocations == nil {
		p.Invocations = noInvocations{}
	}
	read := &history.Service{
		Store: p.Store, Definitions: p.Definitions, Chat: p.Chat, Held: p.Held, DataSets: p.DataSets, Costs: p.Costs, Calls: p.Connectors,
		Questions: p.OutsideAgents,
	}
	return &Service{Service: read, p: p, m: workflows.Measures()}
}

// Ports are the ports s runs on, with their defaults, for internal/triggers.
func (s *Service) Ports() Ports { return s.p }

// Detail is a run with its steps, as the caller may see it.
type Detail = history.Detail

// Start starts a run of a workflow whose trigger is a command, by the
// caller, in the workflow's own channel, where they must be able to post
// (docs/explanation/workflows.md, "Triggers": the command's place is always that channel).
// text is the command's input.
func (s *Service) Start(ctx context.Context, workflowID uuid.UUID, text string) (Detail, error) {
	return s.StartIn(ctx, workflowID, uuid.UUID{}, text)
}

// StartIn is Start in a channel: a workspace workflow's command starts
// its run in a channel its label is on (channelID), where the caller
// may post, unless the workflow paused there. A channel's workflow
// starts in its own channel, whatever channelID says.
func (s *Service) StartIn(ctx context.Context, workflowID, channelID uuid.UUID, text string) (Detail, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Detail{}, err
	}
	w, manages, err := s.startable(ctx, workflowID, channelID)
	if err != nil {
		return Detail{}, err
	}
	r, err := s.Begin(ctx, w, workflows.Started{
		Trigger: "command", TriggerKey: "command:" + uuid.NewV7().String(), StartedBy: p.UserID, Data: commandData(w, p.UserID, text),
	})
	if err != nil {
		return Detail{}, err
	}
	// As a replay of the request gives it: the data only to a manager.
	return s.Shown(ctx, r, manages)
}

// startable is a workflow the caller may start in channelID now, and
// whether they manage it: they read it there, its trigger is a command,
// it is enabled and not paused there, and they may post in its channel.
func (s *Service) startable(ctx context.Context, workflowID, channelID uuid.UUID) (workflows.Workflow, bool, error) {
	w, _, manages, err := s.p.Definitions.AccessIn(ctx, workflowID, channelID)
	if err != nil {
		return w, false, err
	}
	prog, err := engine.Parse(w.Definition)
	if err != nil || prog.TriggerKind() != "command" {
		return w, false, fmt.Errorf("%w: the workflow's trigger is no command", workflows.ErrConflict)
	}
	if !w.Acts() {
		return w, false, fmt.Errorf("%w: the workflow is disabled", workflows.ErrConflict)
	}
	if err := s.pausedHere(ctx, w); err != nil {
		return w, false, err
	}
	if err := s.personOff(ctx, w); err != nil {
		return w, false, err
	}
	// A person's own workflow has no channel: its person starts it
	// (AccessIn let no one else read it), and each step checks its place.
	if !w.Personal() {
		if err := s.p.Chat.CanPost(ctx, w.ChannelID, chat.NewMessage{}); err != nil {
			return w, false, forbidden(err)
		}
	}
	return w, manages, nil
}

// commandData are the trigger's values of w's command with text, started
// by person.
func commandData(w workflows.Workflow, person uuid.UUID, text string) map[string]string {
	data := map[string]string{"trigger.person": person.String()}
	if !w.Personal() {
		data["trigger.place"] = w.ChannelID.String()
	}
	if text != "" {
		data["trigger.text"] = text
	}
	return data
}

// Begin inserts a new run of w's current version and audits it.
func (s *Service) Begin(ctx context.Context, w workflows.Workflow, st workflows.Started) (workflows.Run, error) {
	pol, err := s.PolicyIn(ctx, w, w.ChannelID)
	if err != nil || st.Depth > pol.Limits.RunDepth || w.Personal() && !pol.PersonWorkflows {
		return workflows.Run{}, err
	}
	r, added, err := s.p.Store.InsertRun(ctx, s.NewRun(w, st), pol.Limits.Runs())
	if err != nil || !added {
		return r, err
	}
	s.RecordStart(ctx, r)
	return r, nil
}

// RecordStart audits and counts a run that started: by the person who
// started a command, by nobody for an event or a time. One past the runs
// per hour is counted as ended skipped.
func (s *Service) RecordStart(ctx context.Context, r workflows.Run) {
	if r.State == workflows.RunSkipped {
		s.m.Ended.WithLabelValues(string(r.State)).Inc()
	} else {
		s.m.Started.WithLabelValues(r.Trigger).Inc()
	}
	details := map[string]string{"workflowId": r.WorkflowID.String(), "trigger": r.Trigger, "state": string(r.State)}
	if r.StartedBy != (uuid.UUID{}) {
		details["startedBy"] = r.StartedBy.String()
	}
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.WorkflowRunStarted, Target: target(r), Actor: r.StartedBy, Outcome: audit.OutcomeSuccess, Details: details,
	})
}

// NewRun is a new run of w's current version in w's channel: for a
// workspace workflow the labeled channel it runs in (InChannel), whose
// id its trigger key holds, since one event or time starts a run in each
// channel. A person's own workflow's run belongs to its person.
func (s *Service) NewRun(w workflows.Workflow, st workflows.Started) workflows.Run {
	now := s.p.Now()
	key := st.TriggerKey
	if w.Workspace() {
		key += ":" + w.ChannelID.String()
	}
	r := workflows.Run{
		ID: uuid.NewV7(), WorkflowID: w.ID, Version: w.Version, ChannelID: w.ChannelID, Trigger: st.Trigger, TriggerKey: key,
		StartedBy: st.StartedBy, Depth: st.Depth, Data: st.Data, Position: "/steps/0",
		Deadline: now.Add(workflows.RunTimeout), CreatedAt: now, UpdatedAt: now,
	}
	if w.Personal() {
		r.PersonID = w.OwnerID
	}
	return r
}

// Cancel ends a run that has not ended, for a manager of its workflow.
// What its steps did stays; a step that acts at that moment ends first.
func (s *Service) Cancel(ctx context.Context, runID uuid.UUID) (Detail, error) {
	r, manages, err := s.Readable(ctx, runID)
	switch {
	case err != nil:
		return Detail{}, err
	case !manages:
		return Detail{}, workflows.ErrForbidden
	case r.State.Ended():
		return Detail{}, fmt.Errorf("%w: the run ended", workflows.ErrConflict)
	}
	now := s.p.Now()
	next := r
	next.State, next.WaitUntil, next.UpdatedAt, next.EndedAt = workflows.RunCanceled, time.Time{}, now, now
	if err := s.move(ctx, next, r, nil, workflows.RunEventOf(next)); err != nil {
		return Detail{}, err
	}
	s.recordBy(ctx, audit.WorkflowRunCanceled, next)
	s.closeLeft(ctx, next)
	return s.Shown(ctx, next, true)
}

// Retry lets a failed run go on from the step that failed, on its
// version, for the owner as they are now; a manager of an enabled
// workflow with an owner asks. A run that timed out, whose version is
// gone, or whose version is no longer the workflow's does not: a newer
// version may have a new owner, who never approved the old one. Like a
// new run it waits queued while the runs at once are full.
func (s *Service) Retry(ctx context.Context, runID uuid.UUID) (Detail, error) {
	r, manages, err := s.Readable(ctx, runID)
	switch {
	case err != nil:
		return Detail{}, err
	case !manages:
		return Detail{}, workflows.ErrForbidden
	case r.State != workflows.RunFailed || r.Error == workflows.ErrorTimedOut || r.Error == workflows.ErrorVersionGone ||
		r.Error == workflows.ErrorOwnerChanged || r.Position == "":
		return Detail{}, fmt.Errorf("%w: only a failed run goes on", workflows.ErrConflict)
	case len(r.Data) == 0:
		return Detail{}, workflows.ErrDataExpired
	}
	w, err := s.retryable(ctx, r)
	if err != nil {
		return Detail{}, err
	}
	if err := s.personOff(ctx, w); err != nil {
		return Detail{}, err
	}
	next := r
	next.Error, next.UpdatedAt, next.EndedAt = "", s.p.Now(), time.Time{}
	pol, err := s.PolicyIn(ctx, w, w.ChannelID)
	if err != nil {
		return Detail{}, err
	}
	next, err = s.p.Store.RetryRun(ctx, next, r, pol.Limits.Runs())
	if err != nil {
		return Detail{}, err
	}
	s.recordBy(ctx, audit.WorkflowRunRetried, next)
	return s.Shown(ctx, next, true)
}

// retryable is r's workflow as r would go on in it: enabled, at r's
// version, not paused in r's channel, and, for a workspace workflow,
// still brought there by its label.
func (s *Service) retryable(ctx context.Context, r workflows.Run) (workflows.Workflow, error) {
	w, err := s.workflowOf(ctx, r)
	if err != nil {
		return workflows.Workflow{}, err
	}
	if !w.Acts() || w.Version != r.Version {
		return workflows.Workflow{}, fmt.Errorf("%w: the workflow is disabled or at another version", workflows.ErrConflict)
	}
	if err := s.pausedHere(ctx, w); err != nil {
		return workflows.Workflow{}, err
	}
	return w, s.labeledHere(ctx, w)
}

// recordBy audits a person's act on a run.
func (s *Service) recordBy(ctx context.Context, action audit.Action, r workflows.Run) {
	p, _ := identity.PrincipalFrom(ctx)
	s.p.Audit.Record(ctx, audit.Entry{
		Action: action, Target: target(r), Actor: p.UserID, KeyID: p.KeyID, Outcome: audit.OutcomeSuccess,
		Details: map[string]string{"workflowId": r.WorkflowID.String()},
	})
}

// Of returns the runs that name a person, for their export: started by
// them, or triggered by what they asked, wrote or joined.
func (s *Service) Of(ctx context.Context, userID uuid.UUID) ([]workflows.Run, error) {
	return s.p.Store.RunsOf(ctx, userID)
}

func target(r workflows.Run) string { return "workflow-runs/" + r.ID.String() }

// forbidden maps chat's refusal of the caller to the module's.
func forbidden(err error) error {
	switch {
	case errors.Is(err, chat.ErrNotFound):
		return workflows.ErrNotFound
	case Refused(err):
		return fmt.Errorf("%w: %w", workflows.ErrForbidden, err)
	}
	return err
}

// Refused reports whether chat refused an act, rather than failed: what
// a step's owner may not do there.
func Refused(err error) bool {
	for _, e := range refusals {
		if errors.Is(err, e) {
			return true
		}
	}
	return identity.Refused(err)
}

// refusals are chat's errors that refuse what the caller asked.
var refusals = []error{
	chat.ErrNotFound, chat.ErrForbidden, chat.ErrArchived, chat.ErrNotPoster, chat.ErrEncrypted, chat.ErrInvalidInput, chat.ErrConflict,
}

// PolicyIn is the policy as it applies to w's runs in channelID: a copy
// keeps its source's limits until a version of it is written.
func (s *Service) PolicyIn(ctx context.Context, w workflows.Workflow, channelID uuid.UUID) (workflows.Policy, error) {
	pol, err := s.p.Definitions.ForChannel(ctx, channelID)
	if err == nil && w.CopyLimits {
		pol.Limits = workflows.CopiedLimits(pol.Limits)
	}
	return pol, err
}

// startHeld inserts a held run of w that never waits in the queue: the
// request moves it at once, and the runs per hour bound it as any.
func (s *Service) startHeld(ctx context.Context, w workflows.Workflow, st workflows.Started) (workflows.Run, error) {
	pol, err := s.PolicyIn(ctx, w, w.ChannelID)
	if err != nil {
		return workflows.Run{}, err
	}
	l := pol.Limits.Runs()
	l.AtOnce = math.MaxInt
	run := s.NewRun(w, st)
	run.Held = true
	r, added, err := s.p.Store.InsertRun(ctx, run, l)
	if err != nil || !added {
		return r, err
	}
	s.RecordStart(ctx, r)
	return r, nil
}
