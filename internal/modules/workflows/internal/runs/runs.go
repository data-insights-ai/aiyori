// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package runs runs workflows (ADR 0037, "Durable state"): the triggers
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
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
)

// Definitions are the workflows the runs belong to; the module's
// workflows.Service answers it.
type Definitions interface {
	// Access returns a workflow the caller reads and whether they manage it.
	Access(ctx context.Context, id uuid.UUID) (workflows.Workflow, identity.Principal, bool, error)
	// Pause disables a workflow without a caller.
	Pause(ctx context.Context, w workflows.Workflow, reason string) error
	// Effective is the workspace's policy as it applies, checking no caller.
	Effective(ctx context.Context) (workflows.Policy, error)
}

// Chat is what runs need of conversations, for the caller in the context;
// chat's service and its messages and channels parts answer it.
type Chat interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	// Message gives a message's metadata; its text comes from Bodies.
	Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error)
	Bodies(ctx context.Context, channelID uuid.UUID, messageIDs []uuid.UUID) (map[uuid.UUID]string, error)
	CanPost(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error
	// Readable is nil when the person may read the channel, checking no
	// caller.
	Readable(ctx context.Context, userID, channelID uuid.UUID) error
	// InteractionAnswers lists the answers to the caller's own message's
	// buttons; UpdateInteraction closes them.
	InteractionAnswers(ctx context.Context, messageID, after uuid.UUID, limit int) (chat.Page[chat.InteractionAnswer], error)
	UpdateInteraction(ctx context.Context, messageID uuid.UUID, change chat.InteractionChange) (chat.MessageView, error)
	Post(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, error)
	AddMember(ctx context.Context, channelID, userID uuid.UUID) (chat.Member, error)
	// DropMember takes an account out of a channel, checking no caller.
	DropMember(ctx context.Context, channelID, userID uuid.UUID) error
	// WakeAssistant opens an assistant's answer no message asked for,
	// checking no caller (chat's wake).
	WakeAssistant(ctx context.Context, r wake.Request) error
	// CancelAnswer ends the open answer a run's assistant step opened,
	// checking no caller; ErrForbidden for any other answer.
	CancelAnswer(ctx context.Context, replyID, runID, by uuid.UUID) (chat.Message, error)
}

// Accounts rebuilds a workflow's owner as they are now and keeps the
// service accounts workflows post as; identity answers it.
type Accounts interface {
	// PrincipalOf returns the account as it would authenticate now, an
	// error when it is disabled.
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
	Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
	// ActiveOf returns those of ids whose accounts are enabled.
	ActiveOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	// CreateWorkflowAccount makes a service account that never holds a
	// key, by the caller, which only the module acts as.
	CreateWorkflowAccount(ctx context.Context, displayName string) (identity.User, error)
	DisableIntegrationAccount(ctx context.Context, accountID uuid.UUID) error
}

// Audit records what runs did; the audit service is one.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Ports are what the service is built on.
type Ports struct {
	Store       workflows.Store
	Definitions Definitions
	Chat        Chat
	Accounts    Accounts
	Reminders   Reminders
	Record      Record
	Audit       Audit
	Logger      *slog.Logger
	Now         func() time.Time
	// Held reads the legal holds, which keep run data past its retention;
	// without it no data expires.
	Held workflows.Holds
}

// Service runs workflows.
type Service struct {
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
	return &Service{p: p, m: workflows.Measures()}
}

// Detail is a run with its steps, as the caller may see it.
type Detail struct {
	workflows.Run
	Steps []workflows.StepRun
}

// Start starts a run of a workflow whose trigger is a command, by the
// caller, in the workflow's own channel, where they must be able to post
// (ADR 0037, "Triggers": the command's place is always that channel).
// text is the command's input.
func (s *Service) Start(ctx context.Context, workflowID uuid.UUID, text string) (Detail, error) {
	w, p, manages, err := s.p.Definitions.Access(ctx, workflowID)
	if err != nil {
		return Detail{}, err
	}
	prog, err := engine.Parse(w.Definition)
	if err != nil || prog.TriggerKind() != "command" {
		return Detail{}, fmt.Errorf("%w: the workflow's trigger is no command", workflows.ErrConflict)
	}
	if !w.Enabled || w.OwnerID == (uuid.UUID{}) {
		return Detail{}, fmt.Errorf("%w: the workflow is disabled", workflows.ErrConflict)
	}
	if err := s.p.Chat.CanPost(ctx, w.ChannelID, chat.NewMessage{}); err != nil {
		return Detail{}, forbidden(err)
	}
	data := map[string]string{"trigger.person": p.UserID.String(), "trigger.place": w.ChannelID.String()}
	if text != "" {
		data["trigger.text"] = text
	}
	r, err := s.start(ctx, w, workflows.Started{Trigger: "command", TriggerKey: "command:" + uuid.NewV7().String(), StartedBy: p.UserID, Data: data})
	if err != nil {
		return Detail{}, err
	}
	// As a replay of the request gives it: the data only to a manager.
	return s.detail(ctx, r, manages)
}

// start inserts a new run of w's current version and audits it.
func (s *Service) start(ctx context.Context, w workflows.Workflow, st workflows.Started) (workflows.Run, error) {
	pol, err := s.p.Definitions.Effective(ctx)
	if err != nil || st.Depth > pol.Limits.RunDepth {
		return workflows.Run{}, err
	}
	r, added, err := s.p.Store.InsertRun(ctx, s.newRun(w, st), pol.Limits.Runs())
	if err != nil || !added {
		return r, err
	}
	s.recordStart(ctx, r)
	return r, nil
}

// recordStart audits and counts a run that started: by the person who
// started a command, by nobody for an event or a time. One past the runs
// per hour is counted as ended skipped.
func (s *Service) recordStart(ctx context.Context, r workflows.Run) {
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

func (s *Service) newRun(w workflows.Workflow, st workflows.Started) workflows.Run {
	now := s.p.Now()
	return workflows.Run{
		ID: uuid.NewV7(), WorkflowID: w.ID, Version: w.Version, ChannelID: w.ChannelID, Trigger: st.Trigger, TriggerKey: st.TriggerKey,
		StartedBy: st.StartedBy, Depth: st.Depth, Data: st.Data, Position: "/steps/0",
		Deadline: now.Add(workflows.RunTimeout), CreatedAt: now, UpdatedAt: now,
	}
}

// List returns up to limit runs of a workflow the caller reads, below
// before, the newest first; their data only to its managers. A key
// limited to channels gets only the runs whose own version stays within
// them, as Get does. next is the cursor of the page after, counted on
// the runs read, so one left out does not end the list early; zero when
// there is none.
func (s *Service) List(ctx context.Context, workflowID, before uuid.UUID, limit int) (out []Detail, next uuid.UUID, err error) {
	w, p, manages, err := s.p.Definitions.Access(ctx, workflowID)
	if err != nil {
		return nil, uuid.UUID{}, err
	}
	rs, err := s.p.Store.Runs(ctx, workflowID, before, limit)
	if err != nil {
		return nil, uuid.UUID{}, err
	}
	if n := len(rs); n > 0 && n == limit {
		next = rs[n-1].ID
	}
	reached := map[int]bool{w.Version: true}
	out = make([]Detail, 0, len(rs))
	for _, r := range rs {
		ok, known := reached[r.Version]
		if !known {
			if ok, err = s.reachesVersion(ctx, p, w, r.Version); err != nil {
				return nil, uuid.UUID{}, err
			}
			reached[r.Version] = ok
		}
		if !ok {
			continue
		}
		d, err := s.detail(ctx, r, manages)
		if err != nil {
			return nil, uuid.UUID{}, err
		}
		out = append(out, d)
	}
	return out, next, nil
}

// Get returns a run of a workflow the caller reads; its data only to the
// workflow's managers.
func (s *Service) Get(ctx context.Context, runID uuid.UUID) (Detail, error) {
	r, manages, err := s.access(ctx, runID)
	if err != nil {
		return Detail{}, err
	}
	return s.detail(ctx, r, manages)
}

func (s *Service) detail(ctx context.Context, r workflows.Run, manages bool) (Detail, error) {
	steps, err := s.p.Store.RunSteps(ctx, r.ID)
	if err != nil {
		return Detail{}, err
	}
	if !manages {
		r.Data = nil
	}
	return Detail{Run: r, Steps: steps}, nil
}

// access is a run of a workflow the caller reads. A key limited to
// channels must reach every place of the version the run started with,
// not only of the workflow's current one: an older version may have
// named a place outside its channels.
func (s *Service) access(ctx context.Context, runID uuid.UUID) (workflows.Run, bool, error) {
	r, err := s.p.Store.Run(ctx, runID)
	if err != nil {
		return workflows.Run{}, false, err
	}
	w, p, manages, err := s.p.Definitions.Access(ctx, r.WorkflowID)
	if err != nil || r.Version == w.Version {
		return r, manages, err
	}
	ok, err := s.reachesVersion(ctx, p, w, r.Version)
	if err != nil {
		return workflows.Run{}, false, err
	}
	if !ok {
		return workflows.Run{}, false, workflows.ErrNotFound
	}
	return r, manages, nil
}

// reachesVersion reports whether the caller reaches every place of one
// version of w; a version that is gone reaches only an unlimited caller.
func (s *Service) reachesVersion(ctx context.Context, p identity.Principal, w workflows.Workflow, version int) (bool, error) {
	if !p.Limited() {
		return true, nil
	}
	def, err := s.p.Store.VersionOf(ctx, w.ID, version)
	if err != nil && !errors.Is(err, workflows.ErrNotFound) {
		return false, err
	}
	w.Definition = def
	return workflows.Reaches(p, w), nil
}

// Cancel ends a run that has not ended, for a manager of its workflow.
// What its steps did stays; a step that acts at that moment ends first.
func (s *Service) Cancel(ctx context.Context, runID uuid.UUID) (Detail, error) {
	r, manages, err := s.access(ctx, runID)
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
	s.canceled(ctx, next)
	return s.detail(ctx, next, true)
}

// Retry lets a failed run go on from the step that failed, on its
// version, for the owner as they are now; a manager of an enabled
// workflow with an owner asks. A run that timed out, whose version is
// gone, or whose version is no longer the workflow's does not: a newer
// version may have a new owner, who never approved the old one. Like a
// new run it waits queued while the runs at once are full.
func (s *Service) Retry(ctx context.Context, runID uuid.UUID) (Detail, error) {
	r, manages, err := s.access(ctx, runID)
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
	w, err := s.p.Store.Workflow(ctx, r.WorkflowID)
	if err != nil {
		return Detail{}, err
	}
	if !w.Enabled || w.OwnerID == (uuid.UUID{}) || w.Version != r.Version {
		return Detail{}, fmt.Errorf("%w: the workflow is disabled or at another version", workflows.ErrConflict)
	}
	next := r
	next.Error, next.UpdatedAt, next.EndedAt = "", s.p.Now(), time.Time{}
	pol, err := s.p.Definitions.Effective(ctx)
	if err != nil {
		return Detail{}, err
	}
	next, err = s.p.Store.RetryRun(ctx, next, r, pol.Limits.Runs())
	if err != nil {
		return Detail{}, err
	}
	s.recordBy(ctx, audit.WorkflowRunRetried, next)
	return s.detail(ctx, next, true)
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
	case refused(err):
		return fmt.Errorf("%w: %w", workflows.ErrForbidden, err)
	}
	return err
}

// refused reports whether chat refused an act, rather than failed: what
// a step's owner may not do there.
func refused(err error) bool {
	for _, e := range refusals {
		if errors.Is(err, e) {
			return true
		}
	}
	return errors.Is(err, identity.ErrNotFound) || errors.Is(err, identity.ErrForbidden) || errors.Is(err, identity.ErrUnauthenticated)
}

// refusals are chat's errors that refuse what the caller asked.
var refusals = []error{
	chat.ErrNotFound, chat.ErrForbidden, chat.ErrArchived, chat.ErrNotPoster, chat.ErrEncrypted, chat.ErrInvalidInput, chat.ErrConflict,
}
