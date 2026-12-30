// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
)

// startedKey is the name under which a run keeps the run its start step
// started and waits for.
func startedKey(stepID string) string { return "run.started." + stepID }

// startOther starts the workflow the step names, written in the
// definition, as who acts for the run would start its command
// (startable), one deeper than this run: past the policy's depth the step
// fails, so workflows that start each other end (docs/explanation/workflows.md,
// "Loops"). With waitForEnd the run waits without a process until the started
// one ended, at most until the step's deadline; the started run goes on
// either way, and its failure is this step's result, not its failure.
func (s *Service) startOther(ctx context.Context, a act) (outcome, error) {
	child, failed, err := s.child(ctx, a)
	if err != nil || failed != "" {
		return outcome{failed: failed}, err
	}
	effect := map[string]string{"startedRunId": child.ID.String(), "startedWorkflowId": child.WorkflowID.String()}
	done := outcome{acted: acted(a, a.r.ChannelID, effect), dropped: []string{startedKey(a.step.ID)}}
	if waits, _ := a.step.Fields["waitForEnd"].(bool); !waits {
		return done, nil
	}
	key, deadline := "steps."+a.step.ID+".", deadlineOf(a)
	late := !a.now.Before(deadline)
	if !child.State.Ended() && !late {
		// The started run's end wakes the step (startedEnded); the check now
		// and then only bounds a wake that was lost.
		until := a.now.Add(callRecheck)
		if deadline.Before(until) {
			until = deadline
		}
		return outcome{waitUntil: until, values: map[string]string{startedKey(a.step.ID): child.ID.String()}}, nil
	}
	done.values = map[string]string{key + "timedOut": strconv.FormatBool(!child.State.Ended())}
	if child.State.Ended() {
		done.values[key+"outcome"] = string(child.State)
	}
	return done, nil
}

// child is the run the step started: the one it waits for, else a new
// one, or why it could not start one. A run that went with its workflow
// ended as a canceled one does.
func (s *Service) child(ctx context.Context, a act) (workflows.Run, string, error) {
	if id, err := uuid.Parse(a.r.Data[startedKey(a.step.ID)]); err == nil {
		r, err := s.p.Store.Run(ctx, id)
		if errors.Is(err, workflows.ErrNotFound) {
			return workflows.Run{ID: id, State: workflows.RunCanceled}, "", nil
		}
		return r, "", err
	}
	text, refs, err := s.commandText(a)
	if err != nil {
		return workflows.Run{}, "", err
	}
	authors, err := s.authors(a, refs)
	if err != nil {
		return workflows.Run{}, "", err
	}
	id, err := targetOf(a, "workflowId")
	if err != nil {
		return workflows.Run{}, workflows.ErrorStepFailed, nil //nolint:nilerr // a workflow the definition no longer names fails the step
	}
	w, _, err := s.startable(a.owner, id, a.r.ChannelID)
	if err != nil {
		if notStartable(err) {
			return workflows.Run{}, workflows.ErrorStepFailed, nil
		}
		return workflows.Run{}, "", err
	}
	data := commandData(w, actorID(a.w), text)
	maps.Copy(data, a.r.HandOn(text, onlyTyped(refs), authors...))
	a.r.Lead(data, slices.Contains(slices.Collect(maps.Values(a.prog.StepKinds())), "dataset"))
	// A job that runs twice finds the run by the step's effect id.
	r, err := s.Begin(ctx, w, workflows.Started{
		Trigger: "command", TriggerKey: workflows.StartedPrefix + a.claim.EffectID.String(), Depth: a.r.Depth + 1,
		Data: data,
	})
	if err == nil && r.ID == (uuid.UUID{}) {
		return r, workflows.ErrorRunDepth, nil
	}
	return r, "", err
}

// commandText is the step's text with the run's values as they are: the
// started workflow escapes them where it shows them, and the values it
// names.
func (s *Service) commandText(a act) (filled string, refs []string, err error) {
	text, _ := a.step.Fields["text"].(string)
	filled, err = engine.Fill(text, s.resolver(a))
	return filled, definition.References(text), err
}

// onlyTyped reports whether refs are nothing but what the person who
// started the run typed.
func onlyTyped(refs []string) bool {
	return len(refs) > 0 && !slices.ContainsFunc(refs, func(ref string) bool { return !workflows.HoldsWords(ref) })
}

// notStartable reports whether err refuses a start, rather than failed.
func notStartable(err error) bool {
	for _, e := range []error{workflows.ErrNotFound, workflows.ErrForbidden, workflows.ErrConflict, workflows.ErrInvalidInput, workflows.ErrPersonWorkflowsOff} {
		if errors.Is(err, e) {
			return true
		}
	}
	return Refused(err)
}

// startedEnded wakes the start step that waits for r, which just ended.
// A failure is logged: the step looks again within callRecheck.
func (s *Service) startedEnded(ctx context.Context, r workflows.Run) {
	key, ok := strings.CutPrefix(r.TriggerKey, workflows.StartedPrefix)
	if !ok {
		return
	}
	effect, _, _ := strings.Cut(key, ":") // a workspace workflow's names its channel after it
	id, err := uuid.Parse(effect)
	if err == nil {
		_, err = s.p.Store.WakeStep(ctx, id, s.p.Now())
	}
	if err != nil {
		s.p.Logger.LogAttrs(ctx, slog.LevelWarn, "workflows: a step that waits for a run was not woken",
			slog.String("run", r.ID.String()), slog.Any("error", err))
	}
}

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
	return s.startIn(ctx, workflowID, channelID, uuid.UUID{}, text)
}

// startIn is StartIn by a command typed in the thread of channelID, zero for
// none.
func (s *Service) startIn(ctx context.Context, workflowID, channelID, thread uuid.UUID, text string) (Detail, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Detail{}, err
	}
	w, manages, err := s.startable(ctx, workflowID, channelID)
	if err != nil {
		return Detail{}, err
	}
	data := commandData(w, p.UserID, text)
	if thread != (uuid.UUID{}) && !w.Personal() {
		// A message that takes no replies would lose the workflow its place.
		if err := s.p.Chat.CanPost(ctx, w.ChannelID, chat.NewMessage{ThreadRootID: thread}); err != nil {
			return Detail{}, forbidden(err)
		}
		data[commandThread] = thread.String()
	}
	r, err := s.Begin(ctx, w, workflows.Started{
		Trigger: "command", TriggerKey: "command:" + uuid.NewV7().String(), StartedBy: p.UserID, Data: data,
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
