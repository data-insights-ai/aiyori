// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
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
// first (ADR 0037, "Autonomy": a standing yes is given in a browser).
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
		return outcome{waitUntil: a.r.Deadline, notices: workflows.ConfirmNotice(a.w, to, a.r.ChannelID, a.r.Version)}, nil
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
