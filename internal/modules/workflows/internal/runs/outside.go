// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"strconv"
	"time"
	"uuid"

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
	CallNow(ctx context.Context, c integrations.Call) (integrations.CallOutcome, error)
	CallOutcomeOf(ctx context.Context, id uuid.UUID) (integrations.CallOutcome, error)
	ReceivedBody(ctx context.Context, id uuid.UUID) (integrations.Received, error)
	ForgetReceived(ctx context.Context, id uuid.UUID) error
}

// callRecheck is how long a call step waits before it reads its
// delivery again without being woken: call.settled wakes it at once, so
// this only bounds a wake that was lost.
const callRecheck = time.Hour

// Delivered wakes the run whose call step waits on the delivery id
// (integrations' call.settled), or whose connector step on the call
// (connectors' connector_call.settled). One no run waits on wakes nothing.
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
	if waits, err := s.unconfirmed(ctx, a); err != nil || waits != nil {
		return deref(waits), err
	}
	out, err := s.p.Calls.CallOutcomeOf(ctx, a.claim.EffectID)
	if errors.Is(err, integrations.ErrNotFound) {
		if commandOf(ctx) == nil {
			return s.send(ctx, a)
		}
		// A command that works everywhere answers from its call in the
		// request, as a registered command did.
		var failed *outcome
		if out, failed, err = s.sendNow(ctx, a); failed != nil {
			return *failed, err
		}
		commandOf(ctx).delivered = err == nil && out.Delivered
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
	values["steps."+a.step.ID+".reply"] = replyOf(out.Answer)
	return outcome{values: values, acted: acted(a, a.r.ChannelID, map[string]string{"deliveryId": a.claim.EffectID.String()})}, nil
}

// unconfirmed is how a step that needs the version's confirmation waits
// for it; nil once a session confirmed it.
func (s *Service) unconfirmed(ctx context.Context, a act) (*outcome, error) {
	confirmed, err := s.p.Definitions.Confirmed(ctx, a.w, a.r.Version)
	if err != nil || confirmed {
		return nil, err
	}
	if a.r.Version != a.w.Version {
		// A newer version replaced it, and only the current one can be
		// confirmed: the run ends rather than wait for nothing.
		return &outcome{superseded: true}, nil
	}
	// Confirm wakes the version's waiting runs, as does a newer version;
	// the check now and then only bounds a wake that was lost, and the
	// run's deadline ends one nobody confirms. Its confirmer is asked once per version.
	to, err := s.p.Definitions.Confirmer(ctx, a.w, a.r.Version)
	if err != nil {
		return nil, err
	}
	return &outcome{
		waitUntil: a.now.Add(callRecheck), notices: workflows.ConfirmNotice(a.w, to, a.r.ChannelID, a.r.Version),
		unconfirmed: workflows.UnconfirmedOf(a.w, to, a.r.Version, s.p.Now()),
	}, nil
}

// send queues the step's request and waits for it. A URL the owner may no
// longer reach (an internal host of an owner no longer admin) or demo
// mode fails the step.
func (s *Service) send(ctx context.Context, a act) (outcome, error) {
	owner, err := identity.PrincipalFrom(a.owner)
	if err != nil {
		return outcome{}, err
	}
	if err := s.p.Calls.Call(ctx, s.callOf(a, owner)); err != nil {
		return callRefused(err)
	}
	return outcome{waitUntil: a.now.Add(callRecheck)}, nil
}

// sendNow sends the step's request in the request that waits for it and
// returns its outcome, or the step's when it could not be sent.
func (s *Service) sendNow(ctx context.Context, a act) (integrations.CallOutcome, *outcome, error) {
	owner, err := identity.PrincipalFrom(a.owner)
	if err != nil {
		return integrations.CallOutcome{}, &outcome{}, err
	}
	out, err := s.p.Calls.CallNow(ctx, s.callOf(a, owner))
	if err != nil {
		failed, err := callRefused(err)
		return out, &failed, err
	}
	return out, nil, nil
}

func (s *Service) callOf(a act, owner identity.Principal) integrations.Call {
	url, _ := a.step.Fields["url"].(string)
	return integrations.Call{
		ID: a.claim.EffectID, WorkflowID: a.w.ID, URL: url, Privileged: workflows.Privileged(a.w, owner),
		Body: func(endpointID uuid.UUID) ([]byte, error) { return s.callBody(a, endpointID) },
	}
}

// callRefused fails the step for a call it may no longer send (an
// internal host of an owner no longer admin, demo mode, an event gone);
// any other error may pass.
func callRefused(err error) (outcome, error) {
	if errors.Is(err, integrations.ErrInvalidInput) || errors.Is(err, integrations.ErrForbidden) || errors.Is(err, errNoEvent) {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	return outcome{}, err
}

// replyOf is what an outside service answered to post: its markdown,
// else its text, as outgoing webhooks and commands read it.
func replyOf(answer []byte) string {
	var r struct {
		Markdown string `json:"markdown"`
		Text     string `json:"text"`
	}
	if json.Unmarshal(answer, &r) != nil {
		return ""
	}
	return cmp.Or(r.Markdown, r.Text)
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
	if name, ok := a.r.Data[commandPlaceName]; ok {
		return s.everywhereEvent(a, place, name)
	}
	c, err := s.p.Chat.Channel(a.owner, place)
	if Refused(err) {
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
	if Refused(err) || err == nil && m.Deleted() {
		return nil, errNoEvent
	}
	if err != nil {
		return nil, err
	}
	bodies, err := s.p.Chat.Bodies(a.owner, place, []uuid.UUID{id})
	if Refused(err) {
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

func (noCalls) CallNow(context.Context, integrations.Call) (integrations.CallOutcome, error) {
	return integrations.CallOutcome{}, integrations.ErrForbidden
}

func (noCalls) CallOutcomeOf(context.Context, uuid.UUID) (integrations.CallOutcome, error) {
	return integrations.CallOutcome{}, integrations.ErrNotFound
}

func (noCalls) ReceivedBody(context.Context, uuid.UUID) (integrations.Received, error) {
	return integrations.Received{}, integrations.ErrNotFound
}

func (noCalls) ForgetReceived(context.Context, uuid.UUID) error { return nil }

// AnsweredAction sends a person's answer to the buttons or form of a post
// step's message to the step's action URL, once per message and person,
// as the workflow's account reads it (chat's interaction.answered). A
// message of no such step sends nothing, nor does a workflow whose calls
// no session confirmed, that is paused or off, whose owner cannot act, or
// that is gone.
func (s *Service) AnsweredAction(ctx context.Context, messageID, userID uuid.UUID) error {
	ps, err := s.p.Store.StepOf(ctx, messageID)
	if errors.Is(err, workflows.ErrNotFound) || err == nil && ps.Kind != "post" {
		return nil
	}
	if err != nil {
		return err
	}
	w, url, err := s.actionOf(ctx, ps)
	if err != nil || url == "" {
		return err
	}
	privileged, ok, err := s.privileged(ctx, w)
	if err != nil || !ok {
		return err
	}
	// Read as who posted the message: the account, or a person's own.
	as, failed, err := s.principal(ctx, PosterID(w))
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

// privileged reports whether w may call a host admins listed as internal;
// not ok when its owner may no longer act.
func (s *Service) privileged(ctx context.Context, w workflows.Workflow) (privileged, ok bool, err error) {
	if w.Workspace() {
		return true, true, nil
	}
	owner, err := s.p.Accounts.PrincipalOf(ctx, w.OwnerID, uuid.UUID{})
	if Refused(err) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	return workflows.Privileged(w, owner), true, nil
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
	if url == "" || PosterID(w) == (uuid.UUID{}) || !w.Acts() {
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
	if Refused(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	page, err := s.p.Chat.InteractionAnswers(ctx, messageID, uuid.UUID{}, maxAnswers)
	if Refused(err) {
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
