// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"encoding/json/v2"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// A post step posts its text, or the message a webhook trigger's body
// describes in today's incoming webhook payload; the answers to that
// message's buttons and form go to the step's action URL, sent as a call
// sends (ADR 0037, "Steps").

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
	as, failed, err := s.principal(ctx, w.AccountID)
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
	if url == "" || w.AccountID == (uuid.UUID{}) || !w.Acts() {
		return w, "", nil
	}
	confirmed, err := s.p.Definitions.Confirmed(ctx, w, ps.Version)
	if err != nil || !confirmed {
		return w, "", err
	}
	return w, url, nil
}

// answerBody builds the answer's payload as an incoming webhook's action
// URL receives it, reading message and answer as the workflow's account
// (in ctx), which posted the message; nil when the answer is gone.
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
