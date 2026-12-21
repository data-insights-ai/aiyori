// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"encoding/json/v2"
	"errors"
	"strconv"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Calls sends a workflow's calls and hands it what its webhook trigger
// received; the integrations module answers it, which keeps the secrets,
// signs, guards the way out and retries (ADR 0037, Consequences).
type Calls interface {
	Call(ctx context.Context, c integrations.Call) error
	CallOutcomeOf(ctx context.Context, id uuid.UUID) (integrations.CallOutcome, error)
	ReceivedBody(ctx context.Context, id uuid.UUID) (integrations.Received, error)
	ForgetReceived(ctx context.Context, id uuid.UUID) error
}

// callRecheck is how long a call step waits before it reads its
// delivery again without being woken: call.settled wakes it at once, so
// this only bounds a wake that was lost.
const callRecheck = time.Hour

// Delivered wakes the run whose call step waits on the delivery id
// (integrations' call.settled). A delivery no run waits on wakes nothing.
func (s *Service) Delivered(ctx context.Context, deliveryID uuid.UUID) error {
	_, err := s.p.Store.WakeStep(ctx, deliveryID, s.p.Now())
	return err
}

// call sends a signed request to the URL the step names, written in the
// definition (data never chooses it), through integrations, and waits
// for the delivery without a process: integrations' call.settled wakes
// it. The delivery's id is the step's effect id, so a job that runs twice
// sends once. A version whose calls no session confirmed waits for that
// first (docs/explanation/workflows.md, "Autonomy": a standing yes is given in a browser).
func (s *Service) call(ctx context.Context, a act) (outcome, error) {
	confirmed, err := s.p.Definitions.Confirmed(ctx, a.w, a.r.Version)
	if err != nil {
		return outcome{}, err
	}
	if !confirmed {
		// Confirm wakes the version's waiting runs; the run's deadline
		// ends one nobody confirms. Its confirmer is asked once per version.
		to, err := s.p.Definitions.Confirmer(ctx, a.w, a.r.Version)
		if err != nil {
			return outcome{}, err
		}
		return outcome{
			waitUntil: a.r.Deadline, notices: workflows.ConfirmNotice(a.w, to, a.r.ChannelID, a.r.Version),
			unconfirmed: workflows.UnconfirmedOf(a.w, to, a.r.Version, s.p.Now()),
		}, nil
	}
	out, err := s.p.Calls.CallOutcomeOf(ctx, a.claim.EffectID)
	if errors.Is(err, integrations.ErrNotFound) {
		return s.send(ctx, a)
	}
	switch {
	case err != nil:
		return outcome{}, err
	case !out.Settled:
		return outcome{waitUntil: a.now.Add(callRecheck)}, nil
	case !out.Delivered:
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	values := definition.OpenValues("steps."+a.step.ID+".answer", out.Answer)
	values["steps."+a.step.ID+".status"] = strconv.Itoa(out.StatusCode)
	return outcome{values: values, acted: acted(a, a.r.ChannelID, map[string]string{"deliveryId": a.claim.EffectID.String()})}, nil
}

// send queues the step's request and waits for it. A URL the owner may no
// longer reach (an internal host of an owner no longer admin) or demo
// mode fails the step.
func (s *Service) send(ctx context.Context, a act) (outcome, error) {
	owner, err := identity.PrincipalFrom(a.owner)
	if err != nil {
		return outcome{}, err
	}
	url, _ := a.step.Fields["url"].(string)
	err = s.p.Calls.Call(ctx, integrations.Call{
		ID: a.claim.EffectID, WorkflowID: a.w.ID, URL: url, Privileged: workflows.Privileged(a.w, owner),
		Body: func(endpointID uuid.UUID) ([]byte, error) { return s.callBody(a, endpointID) },
	})
	if errors.Is(err, integrations.ErrInvalidInput) || errors.Is(err, integrations.ErrForbidden) || errors.Is(err, errNoEvent) {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	return outcome{waitUntil: a.now.Add(callRecheck)}, nil
}

// callBody is what a call sends: its fields filled with the run's values
// as they are (a JSON string each, no mention escaped: the receiver is
// no chat), or the trigger's event as outgoing webhooks and slash
// commands send it.
func (s *Service) callBody(a act, endpointID uuid.UUID) ([]byte, error) {
	if a.step.Fields["body"] == "event" {
		return s.event(a, endpointID)
	}
	fields, _ := a.step.Fields["fields"].(map[string]any)
	out := make(map[string]string, len(fields))
	resolve := s.resolver(a)
	for name, v := range fields {
		text, _ := v.(string)
		filled, err := engine.Fill(text, resolve)
		if err != nil {
			return nil, err
		}
		out[name] = filled
	}
	return json.Marshal(out, json.Deterministic(true))
}

// errNoEvent: the trigger's message is gone or no longer readable, so
// there is no event to send.
var errNoEvent = errors.New("workflows: the trigger's message is gone")

// event is the trigger's message or command in today's payload, read as
// the owner; its deliveryId is the call's.
func (s *Service) event(a act, endpointID uuid.UUID) ([]byte, error) {
	place, err := uuid.Parse(a.r.Data["trigger.place"])
	if err != nil {
		return nil, errNoEvent
	}
	c, err := s.p.Chat.Channel(a.owner, place)
	if refused(err) {
		return nil, errNoEvent
	}
	if err != nil {
		return nil, err
	}
	if a.prog.TriggerKind() == "command" {
		person, _ := uuid.Parse(a.r.Data["trigger.person"])
		return json.Marshal(integrations.SlashCommandPayload{
			Type: "command", DeliveryID: a.claim.EffectID, Command: definition.CommandOf(a.w.Definition),
			Arguments: a.r.Data["trigger.text"], ChannelID: place, ChannelName: c.Name, UserID: person, Visibility: "public",
		})
	}
	id, err := uuid.Parse(a.r.Data["trigger.message"])
	if err != nil {
		return nil, errNoEvent
	}
	m, err := s.p.Chat.Message(a.owner, id)
	if refused(err) || err == nil && m.Deleted() {
		return nil, errNoEvent
	}
	if err != nil {
		return nil, err
	}
	bodies, err := s.p.Chat.Bodies(a.owner, place, []uuid.UUID{id})
	if refused(err) {
		return nil, errNoEvent
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(integrations.MessagePostedPayload{
		Type: "message.posted", DeliveryID: a.claim.EffectID, WebhookID: endpointID, ChannelID: place, ChannelName: c.Name,
		MessageID: m.ID, AuthorID: m.AuthorID, ThreadRootID: m.ThreadRootID, Markdown: bodies[id], CreatedAt: m.CreatedAt,
	})
}

// noCalls is Calls without the integrations module, in tests that need
// none: nothing was received, and a call is refused.
type noCalls struct{}

func (noCalls) Call(context.Context, integrations.Call) error { return integrations.ErrForbidden }

func (noCalls) CallOutcomeOf(context.Context, uuid.UUID) (integrations.CallOutcome, error) {
	return integrations.CallOutcome{}, integrations.ErrNotFound
}

func (noCalls) ReceivedBody(context.Context, uuid.UUID) (integrations.Received, error) {
	return integrations.Received{}, integrations.ErrNotFound
}

func (noCalls) ForgetReceived(context.Context, uuid.UUID) error { return nil }

// WebhookReceived starts the runs of the workflow whose webhook trigger
// took the body receivedID (integrations' webhook.received): one in a
// channel's workflow's channel, once its owner may act there, one in each
// channel a workspace workflow's label is on. The body's fields are
// values of the run as text (trigger.body.<field>) and never name a
// target (docs/explanation/workflows.md, "Data fills text, never targets"). It may run again:
// a body starts one run per channel, and is forgotten once they started.
func (s *Service) WebhookReceived(ctx context.Context, workflowID, receivedID uuid.UUID) error {
	body, err := s.p.Calls.ReceivedBody(ctx, receivedID)
	if errors.Is(err, integrations.ErrNotFound) {
		return nil // forgotten after its runs started
	}
	if err != nil {
		return err
	}
	if body.WorkflowID == workflowID {
		if err := s.startFromWebhook(ctx, workflowID, receivedID, body.Body); err != nil {
			return err
		}
	}
	return s.p.Calls.ForgetReceived(ctx, receivedID)
}

func (s *Service) startFromWebhook(ctx context.Context, workflowID, receivedID uuid.UUID, body []byte) error {
	w, err := s.p.Store.Workflow(ctx, workflowID)
	if errors.Is(err, workflows.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	prog, err := engine.Parse(w.Definition)
	if err != nil || !w.Acts() || prog.TriggerKind() != "webhook" {
		return nil //nolint:nilerr // a disabled workflow, or one whose trigger changed, takes the body and starts nothing
	}
	st := workflows.Started{Trigger: "webhook", TriggerKey: "webhook:" + receivedID.String(), Data: definition.OpenValues("trigger.body", body)}
	if w.Personal() {
		// No channel: its person's run, each step checking its place.
		_, err := s.start(ctx, w, st)
		return err
	}
	if !w.Workspace() {
		if _, ok, err := s.placeOfOwner(ctx, w, w.ChannelID); err != nil || !ok {
			return err
		}
		_, err := s.start(ctx, w, st)
		return err
	}
	if s.p.Labels == nil {
		return nil
	}
	places, err := s.p.Labels.Places(ctx, w.LabelID)
	if err != nil {
		return err
	}
	var errs []error
	for _, channelID := range places {
		paused, err := s.p.Store.PausedIn(ctx, w.ID, channelID)
		if err == nil && !paused {
			_, err = s.start(ctx, w.InChannel(channelID), st)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// A post step posts its text, or the message a webhook trigger's body
// describes in today's incoming webhook payload; the answers to that
// message's buttons and form go to the step's action URL, sent as a call
// sends (docs/explanation/workflows.md, "Steps").

// postContent is what a post step posts: its text, or the webhook's
// message with its cards, buttons and form. The body is data, so its
// text has its mentions escaped and nothing in it names a target; false
// when it is no such message.
func (s *Service) postContent(a act) (func() (string, error), func(*chat.NewMessage), bool) {
	if a.step.Fields["message"] != "webhook" {
		return func() (string, error) { return s.fill(a, "text") }, nil, true
	}
	m, err := integrations.ParseWebhookMessage([]byte(a.r.Data["trigger.body"]))
	if err != nil {
		return nil, nil, false
	}
	return func() (string, error) { return mentions.Escape(m.Markdown), nil }, func(msg *chat.NewMessage) {
		msg.Cards, msg.Interaction = m.Cards, m.Interaction
	}, true
}

// AnsweredAction sends a person's answer to the buttons or form of a post
// step's message to the step's action URL, once per message and person,
// as the workflow's account reads it (chat's interaction.answered). A
// message of no such step sends nothing, nor does a workflow whose calls
// no session confirmed, that is paused or off, whose owner cannot act, or
// that is gone.
func (s *Service) AnsweredAction(ctx context.Context, messageID, userID uuid.UUID) error {
	ps, err := s.p.Store.PostOf(ctx, messageID)
	if errors.Is(err, workflows.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	w, url, err := s.actionOf(ctx, ps)
	if err != nil || url == "" {
		return err
	}
	privileged := w.Workspace()
	if !privileged {
		owner, err := s.p.Accounts.PrincipalOf(ctx, w.OwnerID, uuid.UUID{})
		if refused(err) {
			return nil
		}
		if err != nil {
			return err
		}
		privileged = workflows.Privileged(w, owner)
	}
	// Read as who posted the message: the account, or a person's own.
	as, failed, err := s.principal(ctx, posterID(w))
	if err != nil || failed != nil {
		return err
	}
	body, err := s.answerBody(identity.WithPrincipal(ctx, as), ps, messageID, userID)
	if err != nil || body == nil {
		return err
	}
	err = s.p.Calls.Call(ctx, integrations.Call{
		ID: notify.DerivedID(messageID, "workflows.answer", userID), WorkflowID: w.ID, URL: url, Privileged: privileged, Body: body,
	})
	if errors.Is(err, integrations.ErrInvalidInput) || errors.Is(err, integrations.ErrForbidden) {
		return nil // an answer the workflow may no longer send, as a call step that fails
	}
	return err
}

// actionOf is the workflow of a post step and the step's action URL, ""
// when it has none or its version's calls were not confirmed.
func (s *Service) actionOf(ctx context.Context, ps workflows.PostedStep) (workflows.Workflow, string, error) {
	w, err := s.p.Store.Workflow(ctx, ps.WorkflowID)
	if errors.Is(err, workflows.ErrNotFound) {
		return workflows.Workflow{}, "", nil
	}
	if err != nil {
		return workflows.Workflow{}, "", err
	}
	w = w.InChannel(ps.ChannelID)
	def, err := s.p.Store.VersionOf(ctx, w.ID, ps.Version)
	if errors.Is(err, workflows.ErrNotFound) {
		return w, "", nil
	}
	if err != nil {
		return w, "", err
	}
	prog, err := engine.Parse(def)
	if err != nil {
		return w, "", nil //nolint:nilerr // a definition the engine cannot read sends nothing
	}
	step, err := prog.Step(ps.Path)
	if err != nil {
		return w, "", nil //nolint:nilerr // as above
	}
	url, _ := step.Fields["actionUrl"].(string)
	// A paused or disabled workflow sends nothing out, as its calls do not.
	if url == "" || posterID(w) == (uuid.UUID{}) || !w.Acts() {
		return w, "", nil
	}
	confirmed, err := s.p.Definitions.Confirmed(ctx, w, ps.Version)
	if err != nil || !confirmed {
		return w, "", err
	}
	return w, url, nil
}

// answerBody builds the answer's payload as an incoming webhook's action
// URL receives it, reading message and answer as who posted the message
// (in ctx): the workflow's account, or a person's own workflow's person; nil when the answer is gone.
func (s *Service) answerBody(ctx context.Context, ps workflows.PostedStep, messageID, userID uuid.UUID) (func(uuid.UUID) ([]byte, error), error) {
	m, err := s.p.Chat.Message(ctx, messageID)
	if refused(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	page, err := s.p.Chat.InteractionAnswers(ctx, messageID, uuid.UUID{}, maxAnswers)
	if refused(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	for _, a := range page.Items {
		if a.UserID != userID {
			continue
		}
		return func(endpointID uuid.UUID) ([]byte, error) {
			return json.Marshal(integrations.AnswerPayload{
				Type: "interaction.answered", DeliveryID: notify.DerivedID(messageID, "workflows.answer", userID), WebhookID: endpointID,
				ChannelID: ps.ChannelID, MessageID: m.ID, ThreadRootID: m.ThreadRootID,
				Answer: integrations.DeliveredAnswer{UserID: a.UserID, Action: a.Action, Values: integrations.ValuesOf(a.Values), AnsweredAt: a.AnsweredAt},
			})
		}, nil
	}
	return nil, nil
}
