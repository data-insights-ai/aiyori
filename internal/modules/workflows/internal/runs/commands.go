// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

// A command trigger as a slash command (docs/explanation/workflows.md, "Triggers"): the
// composer's menu in a channel lists the commands of its enabled
// workflows, and typing one starts a run as startWorkflowRun does.

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
)

// textHint is the menu's hint for a workflow that reads the command's
// text; one that reads none takes no argument.
const textHint = "[text]"

// Commands are a channel's command workflows as slash commands
// (module.Provides.SlashCommands): its own, then the workspace workflows
// its labels bring, each with its command once, the first's. The
// integrations module asks them after the built-in, the registered and
// the other modules' commands, whose names a workflow may not take (the
// problems commandBuiltin and commandTaken).
type Commands struct{ s *Service }

var _ module.SlashCommands = Commands{}

// Commands is the service's slash command source.
func (s *Service) Commands() Commands { return Commands{s} }

// Commands implements module.SlashCommands: the commands of the enabled
// workflows the caller reads in the channel, each described by the
// workflow's name.
func (c Commands) Commands(ctx context.Context, at module.SlashContext) ([]module.SlashCommand, error) {
	every, err := c.everywhere(ctx, at)
	if err != nil {
		return nil, err
	}
	ws, err := c.commanding(ctx, at)
	if err != nil {
		return nil, err
	}
	var out []module.SlashCommand
	for _, w := range append(every, ws...) {
		name := w.Command()
		if !w.Acts() || slices.ContainsFunc(out, func(o module.SlashCommand) bool { return o.Name == name }) {
			continue
		}
		hint := ""
		// A command that works everywhere sends its text in its event.
		if on, _ := definition.EverywhereOf(w.Definition); on || definition.UsesText(w.Definition) {
			// A copied command shows its own hint, as it did.
			hint = cmp.Or(definition.ArgumentHintOf(w.Definition), textHint)
		}
		out = append(out, module.SlashCommand{Name: name, Description: w.Name, ArgumentHint: hint, Source: module.SlashWorkflow})
	}
	return out, nil
}

// Names implements module.SlashCommands: the commands of the enabled
// workspace workflows, which admins manage and an integration registered
// later may not take. A channel's workflow reserves no name: its owner
// may not hold one against the workspace's admins, nor may their refusal
// tell of a channel they do not read. An integration registered under its
// command runs there instead, which the workflow then says
// (CommandShadowed). A workflow's own command gives way to every other
// source's at save and enabling (the problem commandTaken).
func (c Commands) Names(ctx context.Context) ([]string, error) {
	return c.s.p.Store.WorkspaceCommandNames(ctx)
}

// Run implements module.SlashCommands: the channel's first enabled
// workflow with the command starts a run by the caller, the text after
// the name as its input. One only disabled or paused here is refused as
// startWorkflowRun refuses it; a name none has is another source's.
func (c Commands) Run(ctx context.Context, at module.SlashContext, run module.SlashRun) (module.SlashResult, bool, error) {
	every, err := c.everywhere(ctx, at)
	if err != nil {
		return module.SlashResult{}, false, err
	}
	if i := slices.IndexFunc(every, func(w workflows.Workflow) bool { return w.Command() == run.Name }); i >= 0 {
		result, err := c.answerNow(ctx, every[i], at, run)
		return result, true, err
	}
	ws, err := c.commanding(ctx, at)
	if err != nil {
		return module.SlashResult{}, false, err
	}
	ws = slices.DeleteFunc(ws, func(w workflows.Workflow) bool { return w.Command() != run.Name })
	if len(ws) == 0 {
		return module.SlashResult{}, false, nil
	}
	w := ws[0]
	if i := slices.IndexFunc(ws, workflows.Workflow.Acts); i >= 0 {
		w = ws[i]
	}
	// Starting it is startWorkflowRun's: a key needs its scope, and acts
	// in the workflows' area, as that operation would.
	p, err := identity.PrincipalFrom(ctx)
	if err == nil {
		p, err = p.Doing(identity.ScopeWorkflowWrite)
	}
	if err != nil {
		return module.SlashResult{}, true, fmt.Errorf("%w: %w", workflows.ErrForbidden, err)
	}
	d, err := c.s.startIn(identity.WithPrincipal(ctx, p), w.ID, at.Channel.ID, run)
	if err != nil {
		return module.SlashResult{}, true, err
	}
	return module.SlashResult{Visibility: module.SlashPublic, WorkflowRunID: d.ID}, true, nil
}

// commanding are the workflows with a command the caller reads in the
// channel, as listWorkflows lists them: none for a key without its scope
// (workflow:read), and none where nothing runs: an archived channel, and
// a direct or encrypted one, which is never a place.
func (c Commands) commanding(ctx context.Context, at module.SlashContext) ([]workflows.Workflow, error) {
	ch := at.Channel
	if ch.Archived() || ch.Encrypted || ch.Kind == chat.KindDirect || !at.Caller.Allows(identity.ScopeWorkflowRead) {
		return nil, nil
	}
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	ws, err := c.s.p.Definitions.List(identity.WithPrincipal(ctx, p.ForOperation(identity.ScopeWorkflowRead)), ch.ID)
	if errors.Is(err, workflows.ErrNotFound) {
		return nil, nil
	}
	return slices.DeleteFunc(ws, func(w workflows.Workflow) bool { return w.Command() == "" }), err
}

// A workspace workflow's command may work everywhere, as a registered
// command did before the upgrade copied it (ADR 0037: nothing outside
// notices): listed for whoever may post in a channel or direct
// conversation that takes commands, its leading calls and the post that
// answers it run in the request, whose caller's rights decide as the
// command's did, and the answer comes as the command's came.

// maxInline bounds the steps a command runs in its request: its calls
// before its answer.
const maxInline = 8

// commanded is a command that works everywhere, in the request that runs
// it: where and by whom it was typed, and its answer once a post gave it.
// hold keeps the run's job from being queued while the request moves it.
type commanded struct {
	caller     context.Context
	at         module.SlashContext
	run        module.SlashRun
	visibility string
	answer     *module.SlashResult
	hold       bool
	// delivered: its call reached the outside service, so its invocation
	// closes as delivered.
	delivered bool
}

type commandKey struct{}

// commandOf is the command a request runs, nil in a job.
func commandOf(ctx context.Context) *commanded {
	c, _ := ctx.Value(commandKey{}).(*commanded)
	return c
}

// holding reports whether a move of the request's run queues no job.
func holding(ctx context.Context) bool {
	c := commandOf(ctx)
	return c != nil && c.hold && c.answer == nil
}

// The run's data of the command's place as the caller of one that works
// everywhere saw it, which its event sends, of the thread a command was
// typed in, of the command a person typed for others to see and the
// workflow's name then (keepTyped), and that a message shows it: a
// definition cannot name them.
const (
	commandPlaceName = "command.placeName"
	commandThread    = "command.threadRootId"
	commandName      = "command.name"
	commandWorkflow  = "command.workflowName"
	commandShown     = "command.shown"
)

// commandRoot is the thread the run's command was typed in, zero for none
// in place: the run posts there, so whom it asks reads that thread.
func commandRoot(a act, place uuid.UUID) uuid.UUID {
	root, err := uuid.Parse(a.r.Data[commandThread])
	if err != nil || a.r.Data["trigger.place"] != place.String() {
		return uuid.UUID{}
	}
	return root
}

// commandThreadStands reports whether the run's command was typed in a
// thread of place whose first message is still there.
func (s *Service) commandThreadStands(a act, place uuid.UUID) bool {
	root := commandRoot(a, place)
	return root != (uuid.UUID{}) && !errors.Is(s.p.Chat.CanPost(a.owner, place, chat.NewMessage{ThreadRootID: root}), chat.ErrNoThread)
}

// everywhere are the workflows whose command works in every
// conversation that takes commands.
func (c Commands) everywhere(ctx context.Context, at module.SlashContext) ([]workflows.Workflow, error) {
	if at.Channel.Encrypted || at.Channel.Archived() {
		return nil, nil
	}
	ws, err := c.s.p.Store.Everywhere(ctx)
	if err != nil {
		return nil, err
	}
	// One paused in this conversation neither lists nor answers its
	// command here, as a run of it here is refused.
	out := ws[:0]
	for _, w := range ws {
		err := c.s.pausedHere(ctx, w.InChannel(at.Channel.ID))
		if errors.Is(err, workflows.ErrConflict) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, nil
}

// answerNow runs an everywhere command's workflow in the request: the
// caller must be able to post there (and in the thread), as for a
// registered command, and the workflow must not be paused there. The
// call is an invocation of the workflow's account (ADR 0040), refused
// past the chain of agents' depth and open while its answer posts, so
// the answer counts its hops.
func (c Commands) answerNow(
	ctx context.Context, w workflows.Workflow, at module.SlashContext, run module.SlashRun,
) (result module.SlashResult, err error) {
	s := c.s
	if err := s.p.Chat.CanPost(ctx, at.Channel.ID, chat.NewMessage{ThreadRootID: run.ThreadRootID}); err != nil {
		return module.SlashResult{}, forbidden(err)
	}
	here := w.InChannel(at.Channel.ID)
	if err := s.pausedHere(ctx, here); err != nil {
		return module.SlashResult{}, err
	}
	invocation := uuid.NewV7()
	fired, err := s.p.Invocations.FireCommand(ctx, invocation, w.AccountID, at.Caller.UserID, at.Channel.ID)
	if err != nil {
		return module.SlashResult{}, err
	}
	if !fired {
		return module.SlashResult{}, fmt.Errorf("%w: /%s: the chain of agents is too deep", workflows.ErrConflict, run.Name)
	}
	_, visibility := definition.EverywhereOf(w.Definition)
	cmd := &commanded{caller: ctx, at: at, run: run, visibility: visibility}
	// The close is deferred, so it runs on a panic too, and outlives a
	// canceled request: an open firing would raise the depth of the
	// account's messages for good.
	defer func() {
		err = errors.Join(err, s.p.Invocations.CommandDelivered(context.WithoutCancel(ctx), invocation, cmd.delivered))
	}()
	return c.runNow(ctx, here, cmd)
}

// runNow starts the command's run held and moves it in the request until
// a post answered, at most maxInline steps.
func (c Commands) runNow(ctx context.Context, w workflows.Workflow, cmd *commanded) (module.SlashResult, error) {
	s, at, run := c.s, cmd.at, cmd.run
	data := map[string]string{
		"trigger.person": at.Caller.UserID.String(), "trigger.place": at.Channel.ID.String(), commandPlaceName: at.Channel.Name,
	}
	if run.ThreadRootID != (uuid.UUID{}) {
		data[commandThread] = run.ThreadRootID.String()
	}
	if cmd.visibility == string(module.SlashPublic) && at.Channel.Kind != chat.KindDirect {
		if err := s.keepTyped(ctx, w, at.Caller.UserID, run.Name, data); err != nil {
			return module.SlashResult{}, err
		}
	}
	if run.Arguments != "" {
		data["trigger.text"] = run.Arguments
	}
	st := workflows.Started{Trigger: "command", TriggerKey: "command:" + uuid.NewV7().String(), StartedBy: at.Caller.UserID, Data: data}
	r, err := s.startHeld(ctx, w, st)
	if err != nil {
		return module.SlashResult{}, err
	}
	if r.State == workflows.RunSkipped {
		return module.SlashResult{}, fmt.Errorf("%w: /%s ran too often this hour", workflows.ErrConflict, run.Name)
	}
	inRequest := context.WithValue(ctx, commandKey{}, cmd)
	for n := 0; n < maxInline && cmd.answer == nil; n++ {
		// The last move the request makes queues the job of what is left.
		cmd.hold = n < maxInline-1
		if err := s.Advance(inRequest, r.ID); err != nil {
			return module.SlashResult{}, err
		}
		if r, err = s.p.Store.Run(ctx, r.ID); err != nil || r.State != workflows.RunRunning {
			break
		}
	}
	if err != nil {
		return module.SlashResult{}, err
	}
	if cmd.answer == nil {
		return module.SlashResult{}, fmt.Errorf("%w: /%s did not answer", integrations.ErrUnavailable, run.Name)
	}
	return *cmd.answer, nil
}

// answerCommand posts a command's answer as its registered command did:
// to the caller alone for a private command, an empty text or a direct
// conversation, else in the conversation as the workflow's account, in
// the caller's thread; the account joins it, added by the caller, at its
// first answer there. Its text is the reply as written. Outside the
// request that runs the command the step fails: nothing answers it later.
func (s *Service) answerCommand(ctx context.Context, a act) (outcome, error) {
	cmd := commandOf(ctx)
	if cmd == nil {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	raw, _ := a.step.Fields["text"].(string)
	text, err := engine.Fill(raw, s.resolver(a))
	if err != nil {
		return outcome{}, err
	}
	place := cmd.at.Channel.ID
	if cmd.visibility == string(module.SlashPrivate) || text == "" || cmd.at.Channel.Kind == chat.KindDirect {
		cmd.answer = &module.SlashResult{Visibility: module.SlashPrivate, Markdown: text}
		return outcome{acted: acted(a, place, nil)}, nil
	}
	if failed, err := s.joinAsCaller(ctx, cmd, a, place); failed != nil || err != nil {
		return deref(failed), err
	}
	m, err := s.p.Chat.Post(a.owner, place, chat.NewMessage{ID: a.claim.EffectID, Markdown: text, ThreadRootID: cmd.run.ThreadRootID, Run: postingRun(a)})
	if Refused(err) {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	cmd.answer = &module.SlashResult{Visibility: module.SlashPublic, MessageID: m.ID}
	return outcome{
		values: map[string]string{"steps." + a.step.ID + ".message": m.ID.String()},
		acted:  acted(a, place, map[string]string{"messageId": m.ID.String()}),
	}, nil
}

// joinAsCaller adds the workflow's account to the place, as the caller,
// unless it is a member, and keeps the place, so the account leaves it
// with the workflow.
func (s *Service) joinAsCaller(ctx context.Context, cmd *commanded, a act, place uuid.UUID) (*outcome, error) {
	joined, err := s.p.Chat.Channel(a.owner, place)
	if err != nil && !Refused(err) {
		return nil, err
	}
	if err != nil || joined.Role == "" {
		if _, err := s.p.Chat.AddMember(cmd.caller, place, a.w.AccountID); err != nil {
			if Refused(err) {
				return &outcome{failed: workflows.ErrorStepFailed}, nil
			}
			return nil, err
		}
	}
	err = s.p.Store.JoinPlace(ctx, a.w.ID, a.w.AccountID, place)
	if errors.Is(err, workflows.ErrNotFound) {
		return &outcome{failed: workflows.ErrorStepFailed}, nil
	}
	return nil, err
}

// everywhereEvent is a command that works everywhere in today's payload,
// with the place as its caller saw it and their thread, as a registered
// command sent it.
func (s *Service) everywhereEvent(a act, place uuid.UUID, placeName string) ([]byte, error) {
	person, _ := uuid.Parse(a.r.Data["trigger.person"])
	thread, _ := uuid.Parse(a.r.Data[commandThread])
	_, visibility := definition.EverywhereOf(a.w.Definition)
	return json.Marshal(integrations.SlashCommandPayload{
		Type: "command", DeliveryID: a.claim.EffectID, Command: definition.CommandOf(a.w.Definition), Arguments: a.r.Data["trigger.text"],
		ChannelID: place, ChannelName: placeName, UserID: person, ThreadRootID: thread, Visibility: visibility,
	})
}
