// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
)

// MessagePosted starts the runs of the workflows whose message trigger
// listens in the channel and matches the message. It is the relay's, on
// chat's message.posted, and may run again: a message starts one run per
// workflow. Each workflow reads the message as its owner, so it hears
// only where the owner reads. Only a person's message fires one: a
// workflow's own posts (its service account, or a person's own workflow's
// marked as automation), an assistant's answer and an integration's
// message fire none, so no workflow loops on itself
// (docs/explanation/workflows.md, "Limits"). An end-to-end encrypted or direct conversation is
// never a place.
func (s *Service) MessagePosted(ctx context.Context, channelID, messageID uuid.UUID) error {
	ws, err := s.triggered(ctx, "message", channelID)
	if err != nil {
		return err
	}
	// Every workflow reads the same message: its author is asked about once.
	var authorActive *bool
	active := func(author uuid.UUID) (bool, error) {
		if authorActive == nil {
			ok, err := s.active(ctx, author)
			if err != nil {
				return false, err
			}
			authorActive = &ok
		}
		return *authorActive, nil
	}
	var errs []error
	for _, w := range ws {
		errs = append(errs, s.heardMessage(ctx, w, channelID, messageID, active))
	}
	return errors.Join(errs...)
}

func (s *Service) heardMessage(ctx context.Context, w workflows.Workflow, channelID, messageID uuid.UUID, active func(uuid.UUID) (bool, error)) error {
	owner, ok, err := s.placeOfOwner(ctx, w, channelID)
	if err != nil || !ok {
		return err
	}
	m, err := s.p.Chat.Message(owner, messageID)
	if refused(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if m.ChannelID != channelID || m.Deleted() || m.AuthorKind != identity.KindPerson || m.Automation != nil {
		return nil
	}
	if ok, err := active(m.AuthorID); err != nil || !ok {
		return err
	}
	prog, err := engine.Parse(w.Definition)
	if err != nil {
		return nil
	}
	ok, err = s.matches(owner, prog.Trigger(), m)
	if err != nil || !ok {
		return err
	}
	_, err = s.start(ctx, w, workflows.Started{Trigger: "message", TriggerKey: "message:" + messageID.String(), Data: map[string]string{
		"trigger.message": messageID.String(), "trigger.author": m.AuthorID.String(), "trigger.place": channelID.String(),
	}})
	return err
}

// matches reports whether a message matches a message trigger: its
// sender, a file, any of its words, its pattern; each that is set.
func (s *Service) matches(owner context.Context, trigger map[string]any, m chat.MessageView) (bool, error) {
	if sender, _ := trigger["senderId"].(string); sender != "" && sender != m.AuthorID.String() {
		return false, nil
	}
	if withFile, _ := trigger["withFile"].(bool); withFile && len(m.Attachments) == 0 {
		return false, nil
	}
	words, _ := trigger["words"].([]any)
	pattern, _ := trigger["pattern"].(string)
	if len(words) == 0 && pattern == "" {
		return true, nil
	}
	bodies, err := s.p.Chat.Bodies(owner, m.ChannelID, []uuid.UUID{m.ID})
	if refused(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	text := bodies[m.ID]
	if len(words) > 0 && !hasWord(text, words) {
		return false, nil
	}
	if pattern != "" {
		re, err := regexp.Compile(pattern)
		if err != nil || !re.MatchString(text) {
			return false, nil
		}
	}
	return true, nil
}

// hasWord reports whether text holds any of words, each a word or a
// phrase ("follow-up", "status update"), regardless of case.
func hasWord(text string, words []any) bool {
	return slices.ContainsFunc(words, func(w any) bool {
		word, _ := w.(string)
		return search.HasPhrase(text, word)
	})
}

// MemberAdded starts the runs of the workflows whose member trigger
// listens in the channel, once per workflow and person who joined. Like
// MessagePosted it is the relay's, on chat's member.added.
func (s *Service) MemberAdded(ctx context.Context, channelID, userID uuid.UUID) error {
	if userID == (uuid.UUID{}) {
		return nil
	}
	ws, err := s.triggered(ctx, "member", channelID)
	if err != nil || len(ws) == 0 {
		return err
	}
	kinds, err := s.p.Accounts.Kinds(ctx, []uuid.UUID{userID})
	if err != nil || kinds[userID] != identity.KindPerson {
		return err
	}
	if active, err := s.active(ctx, userID); err != nil || !active {
		return err
	}
	var errs []error
	for _, w := range ws {
		_, ok, err := s.placeOfOwner(ctx, w, channelID)
		if err != nil || !ok {
			errs = append(errs, err)
			continue
		}
		_, err = s.start(ctx, w, workflows.Started{Trigger: "member", TriggerKey: "member:" + userID.String(), Data: map[string]string{
			"trigger.member": userID.String(), "trigger.place": channelID.String(),
		}})
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// triggered are the workflows whose trigger of kind listens in channelID:
// the channels' own, and the workspace workflows its labels bring, each
// as it runs there.
func (s *Service) triggered(ctx context.Context, kind string, channelID uuid.UUID) ([]workflows.Workflow, error) {
	ws, err := s.p.Store.Triggered(ctx, kind, channelID)
	if err != nil {
		return nil, err
	}
	brought, err := s.labeled(ctx, kind, channelID)
	return append(ws, brought...), err
}

// placeOfOwner is what acts for w in the channel now (Actor), if anything
// may: the owner who reads it, or a workspace workflow's account in it.
// No direct or end-to-end encrypted conversation is a place.
func (s *Service) placeOfOwner(ctx context.Context, w workflows.Workflow, channelID uuid.UUID) (context.Context, bool, error) {
	as, lost, err := s.Actor(ctx, w, channelID)
	return as, lost == "" && err == nil, err
}

// owner is a context that acts as w's owner as they authenticate now,
// without any key: a workflow is its owner's, not the key's that enabled
// it (docs/explanation/workflows.md, "Identity").
func (s *Service) owner(ctx context.Context, w workflows.Workflow) (context.Context, error) {
	if w.OwnerID == (uuid.UUID{}) {
		return nil, identity.ErrNotFound
	}
	p, err := s.p.Accounts.PrincipalOf(ctx, w.OwnerID, uuid.UUID{})
	if err != nil {
		return nil, err
	}
	return identity.WithPrincipal(ctx, p), nil
}

// Round wakes the runs whose wait ended, ends the runs past their
// deadline, gives a running run whose job is gone a new one, and fires
// the schedules that are due and the triggers on overdue entries; every api replica runs it, and each claims
// different rows.
func (s *Service) Round(ctx context.Context) error {
	now := s.p.Now()
	// Each part goes on whatever another met: a run or a schedule that keeps
	// failing never stops the other workflows.
	_, waking := s.p.Store.WakeRuns(ctx, now, maxPerRound)
	overdue := s.endOverdue(ctx, now)
	_, idle := s.p.Store.RequeueIdle(ctx, now.Add(-idleAfter), maxPerRound)
	err := errors.Join(waking, overdue, idle, s.fireDue(ctx, now), s.fireOverdue(ctx, now), s.cancelAbandoned(ctx, uuid.UUID{}, now))
	s.measure(ctx, now)
	return err
}

// fireDue fires the schedules that are due, up to maxPerRound. One that
// fails stays due for the next round, and the others fire.
func (s *Service) fireDue(ctx context.Context, now time.Time) error {
	fire := func(w workflows.Workflow, due time.Time, current bool) (time.Time, []workflows.Start, error) {
		return s.fire(ctx, w, due, current, now)
	}
	var failed []uuid.UUID
	var errs []error
	for range maxPerRound {
		id, started, err := s.p.Store.DueSchedule(ctx, now, failed, fire)
		if err != nil {
			errs = append(errs, fmt.Errorf("schedule of workflow %s: %w", id, err))
			failed = append(failed, id)
		}
		if id == (uuid.UUID{}) {
			break // none is due, or they cannot be read
		}
		for _, r := range started {
			s.recordStart(ctx, r)
		}
	}
	return errors.Join(errs...)
}

// idleAfter is how long a running run may go unmoved before the round
// enqueues its job again: one step's job ends within jobs.Timeout, so a
// run idle longer has none, or one River waits to retry; a second job
// beside that one does no harm, and later rounds add no third.
const idleAfter = 15 * time.Minute

// endOverdue fails as timedOut the runs past their deadline, queued,
// running or waiting alike (docs/explanation/workflows.md, "Limits"): a run whose job River
// gave up on, or that waits in the queue, ends too. A run another
// replica moved meanwhile is left to it.
func (s *Service) endOverdue(ctx context.Context, now time.Time) error {
	overdue, err := s.p.Store.OverdueRuns(ctx, now, maxPerRound)
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range overdue {
		w, err := s.workflowOf(ctx, r)
		if errors.Is(err, workflows.ErrNotFound) {
			continue
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, s.end(ctx, w, r, nil, workflows.ErrorTimedOut))
	}
	return errors.Join(errs...)
}

// maxPerRound bounds what one round does of each kind; the next round
// takes the rest.
const maxPerRound = 100

// fire is the next time of w's schedule after now and, when the time due
// is the current version's, the runs it starts: one in a channel's
// workflow's channel, one in each channel a workspace workflow's label is
// on (fireWorkspace). After downtime the missed times fire once (docs/explanation/workflows.md, "Triggers"). An owner who cannot act starts nothing.
func (s *Service) fire(ctx context.Context, w workflows.Workflow, due time.Time, current bool, now time.Time) (time.Time, []workflows.Start, error) {
	next := now.AddDate(1, 0, 0)
	prog, err := engine.Parse(w.Definition)
	if err != nil {
		return next, nil, nil //nolint:nilerr // a stored definition the engine cannot read fires nothing
	}
	if at, ok := engine.NextFire(prog.Trigger(), now); ok {
		next = at
	}
	if !current {
		return next, nil, nil
	}
	st := workflows.Started{Trigger: "schedule", TriggerKey: "schedule:" + due.UTC().Format(time.RFC3339), Data: map[string]string{
		"trigger.time": due.UTC().Format(time.RFC3339),
	}}
	if w.Workspace() {
		starts, err := s.fireWorkspace(ctx, w, st)
		return next, starts, err
	}
	if _, err := s.owner(ctx, w); err != nil {
		if refused(err) {
			return next, nil, nil // as placeOfOwner
		}
		return next, nil, err // the next round fires it
	}
	// The channel's runs are counted with its own limits.
	pol, err := s.policyIn(ctx, w, w.ChannelID)
	if err != nil || w.Personal() && !pol.PersonWorkflows {
		return next, nil, err
	}
	return next, []workflows.Start{{Run: s.newRun(w, st), Limits: pol.Limits.Runs()}}, nil
}

// active reports whether a person's account is enabled. An event the
// relay delivers late may name a person disabled or erased meanwhile: it
// starts no run, so no run keeps the id erasure took off the others.
func (s *Service) active(ctx context.Context, person uuid.UUID) (bool, error) {
	ids, err := s.p.Accounts.ActiveOf(ctx, []uuid.UUID{person})
	return slices.Contains(ids, person), err
}

// measure sets the gauges of the runs not ended. It comes last and fails
// no round: a query for metrics must not stop runs and schedules. A
// failure is logged and counted, and the gauges keep their last values.
func (s *Service) measure(ctx context.Context, now time.Time) {
	open, oldest, err := s.p.Store.OpenRuns(ctx)
	if err != nil {
		s.m.MeasureFailures.Inc()
		s.p.Logger.LogAttrs(ctx, slog.LevelWarn, "workflows: the runs not ended could not be counted", slog.Any("error", err))
		return
	}
	for _, st := range []workflows.RunState{workflows.RunQueued, workflows.RunRunning, workflows.RunWaiting} {
		s.m.Open.WithLabelValues(string(st)).Set(float64(open[st]))
	}
	idle := 0.0
	if !oldest.IsZero() {
		idle = now.Sub(oldest).Seconds()
	}
	s.m.Idle.Set(idle)
}
