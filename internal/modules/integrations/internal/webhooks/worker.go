// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks

import (
	"context"
	"encoding/json/v2"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// The worker's bounds: a round takes up to deliveryBatch due deliveries,
// sent on deliveryLanes at once.
const (
	deliveryBatch = 20
	deliveryLanes = 4
)

// Work is the delivery worker's run (rho-kit's batchworker, woken when a
// delivery is queued, else every interval, which also catches those whose
// lease ran out): rounds until one finds nothing due, then it drops the
// log older than the retention. While the module is switched off it only
// drops the log (module.Open): the log goes at its time whatever a
// switch says.
func (s *Service) Work(ctx context.Context) error {
	for module.Open(ctx) {
		n, err := s.DeliverDue(ctx)
		if err != nil {
			return err
		}
		if n == 0 {
			break
		}
	}
	_, err := s.Store.DeleteDeliveriesBefore(ctx, s.Now().Add(-s.Keep))
	return err
}

// DeliverDue is one round (egress.InTurns): up to deliveryBatch due
// deliveries on deliveryLanes lanes, never two of one integration at once,
// so one member's slow or flooded receiver holds one lane and the others'
// deliveries go on. It returns how many it took.
func (s *Service) DeliverDue(ctx context.Context) (int, error) {
	claim := func(ctx context.Context, now, until time.Time, busy []uuid.UUID) (integrations.Delivery, bool, error) {
		due, err := s.Store.ClaimDue(ctx, now, until, 1, busy)
		if err != nil || len(due) == 0 {
			return integrations.Delivery{}, false, err
		}
		return due[0], true, nil
	}
	turns := egress.Turns{Lanes: deliveryLanes, Batch: deliveryBatch, Lease: s.Lease, Now: s.Now}
	return egress.InTurns(ctx, turns, func(d integrations.Delivery) uuid.UUID { return d.IntegrationID }, claim, s.attempt, s.finish)
}

// finish stores the outcome while the lease holds; when it ran out and
// another worker took the delivery (batchworker.ErrLeaseLost, which
// DrainLeased passes over), that worker's outcome counts. A pause of its
// receiver that changes nothing a person sees (egress.Unchanged) is stored
// without an event, so a receiver that stays down costs a claim a minute
// and nothing more.
func (s *Service) finish(ctx context.Context, claimed, d integrations.Delivery, lease time.Time) error {
	if err := s.finishDelivery(ctx, claimed, d, lease); err != nil {
		return err
	}
	// After the delivery's own outcome: a lost lease leaves the
	// invocation to the worker that holds it.
	return s.invocationEnded(ctx, d)
}

// finishDelivery stores d's outcome, with its event when it changed what
// a person sees.
func (s *Service) finishDelivery(ctx context.Context, claimed, d integrations.Delivery, lease time.Time) error {
	d.UpdatedAt = s.Now()
	if egress.Unchanged(claimed.Attempt, d.Attempt) {
		return s.Store.FinishDelivery(ctx, d, lease)
	}
	e, ok, err := s.deliveryEvent(ctx, d)
	if err != nil {
		return err
	}
	if !ok {
		return s.Store.FinishDelivery(ctx, d, lease)
	}
	return s.Emit(ctx, e, func(ctx context.Context, tx integrations.Store) error { return tx.FinishDelivery(ctx, d, lease) })
}

// deliveryEvent tells of d's new status: on its channel for a channel's
// webhook, to who manages the account for a service account's, whose
// deliveries are of conversations whose members are not to learn of it.
// False when its integration or account is gone: nobody looks at its log.
func (s *Service) deliveryEvent(ctx context.Context, d integrations.Delivery) (integrations.Event, bool, error) {
	h, err := s.Store.IntegrationByID(ctx, d.IntegrationID)
	if errors.Is(err, integrations.ErrNotFound) {
		return integrations.Event{}, false, nil
	}
	if err != nil {
		return integrations.Event{}, false, err
	}
	if h.Kind != integrations.KindAccount {
		return integrations.DeliveryEvent(d), true, nil
	}
	account, err := s.Accounts.ServiceAccount(ctx, h.AccountID)
	if errors.Is(err, identity.ErrNotFound) {
		return integrations.Event{}, false, nil
	}
	if err != nil {
		return integrations.Event{}, false, err
	}
	return integrations.AccountDeliveryEvent(account, d), true, nil
}

// outgoingPayload is what an outgoing webhook receives.
type outgoingPayload struct {
	Type         string    `json:"type"`
	DeliveryID   uuid.UUID `json:"deliveryId"`
	WebhookID    uuid.UUID `json:"webhookId"`
	ChannelID    uuid.UUID `json:"channelId"`
	ChannelName  string    `json:"channelName"`
	MessageID    uuid.UUID `json:"messageId"`
	AuthorID     uuid.UUID `json:"authorId"`
	ThreadRootID uuid.UUID `json:"threadRootId,omitzero"`
	Markdown     string    `json:"markdown"`
	CreatedAt    time.Time `json:"createdAt"`
}

// Reply is what an outside service may answer: text to post, in
// Markdown, or in "text" as Slack's tools send it.
type Reply struct {
	Markdown string `json:"markdown"`
	Text     string `json:"text"`
}

// Body is the text to post: the Markdown when the service sent it, else
// Slack's "text".
func (r Reply) Body() string {
	if r.Markdown != "" {
		return r.Markdown
	}
	return r.Text
}

// attempt sends a delivery once and returns it with its outcome; the
// claim counted the attempt.
func (s *Service) attempt(ctx context.Context, d integrations.Delivery) integrations.Delivery {
	h, err := s.Store.IntegrationByID(ctx, d.IntegrationID)
	if err != nil {
		return s.outcome(d, 0, err)
	}
	if h.Kind == integrations.KindAccount {
		return s.attemptAccount(ctx, h, d)
	}
	if h.PausedAt != nil {
		d.Status, d.NextAttemptAt, d.Error = egress.DeliverySkipped, nil, "the webhook is paused"
		return d
	}
	as := integrations.AsAccount(ctx, h.AccountID)
	if d.AnsweredBy != (uuid.UUID{}) {
		return s.attemptAnswer(as, h, d)
	}
	payload, root, err := s.payload(as, h, d)
	if integrations.NotFound(err) {
		return skipped(d)
	}
	if err != nil {
		return s.outcome(d, 0, err)
	}
	resp, err := s.Send(ctx, h, payload, d.ID)
	if err != nil {
		return s.outcome(d, resp.Status, err)
	}
	d = s.outcome(d, resp.Status, nil)
	if err := s.postReply(ctx, h, root, resp.Body); err != nil {
		d.Error = "the reply was not posted"
	}
	return d
}

// payload builds the body for d, reading the message as the webhook's
// account, so a webhook whose account left a private channel sends nothing.
func (s *Service) payload(ctx context.Context, h integrations.Integration, d integrations.Delivery) ([]byte, uuid.UUID, error) {
	m, err := s.Chat.Message(ctx, d.MessageID)
	if err != nil {
		return nil, uuid.UUID{}, err
	}
	if m.Deleted() {
		return nil, uuid.UUID{}, integrations.ErrNotFound
	}
	c, err := s.Chat.Channel(ctx, h.ChannelID)
	if err != nil {
		return nil, uuid.UUID{}, err
	}
	bodies, err := s.Bodies.Bodies(ctx, h.ChannelID, []uuid.UUID{m.ID})
	if errors.Is(err, chat.ErrEncrypted) {
		return nil, uuid.UUID{}, integrations.ErrNotFound
	}
	if err != nil {
		return nil, uuid.UUID{}, err
	}
	body, err := json.Marshal(outgoingPayload{
		Type: "message.posted", DeliveryID: d.ID, WebhookID: h.ID, ChannelID: h.ChannelID, ChannelName: c.Name,
		MessageID: m.ID, AuthorID: m.AuthorID, ThreadRootID: m.ThreadRootID, Markdown: bodies[m.ID], CreatedAt: m.CreatedAt,
	})
	return body, m.ThreadRootID, err
}

// Send POSTs body signed with the integration's secret and, when it has
// one, with its bearer token (integrations.ChangeBearer). Only the
// request carries the token: the egress client drops it on a redirect to
// another host, and neither the delivery log nor the audit log holds it.
func (s *Service) Send(ctx context.Context, h integrations.Integration, body []byte, deliveryID uuid.UUID) (egress.Response, error) {
	headers, err := egress.Signed(s.SecretOf(h.SecretSalt), body, s.Now, deliveryID.String())
	if err != nil {
		return egress.Response{}, err
	}
	auth, err := s.Authorization(ctx, h)
	if err != nil {
		return egress.Response{}, err
	}
	if auth != "" {
		headers["Authorization"] = auth
	}
	return s.deliver(ctx, egress.Request{URL: h.URL, Body: body, Headers: headers, Internal: h.Privileged, Receiver: h.ID.String()})
}

// deliver sends a signed request of a webhook, a command or a share; an
// answer outside 2xx is egress.ErrStatus, which a delivery retries.
func (s *Service) deliver(ctx context.Context, r egress.Request) (egress.Response, error) {
	return egress.Accepted(s.Sender.Send(ctx, r))
}

// postReply posts the answer an outgoing webhook gave, in the thread of
// the message it answers; an empty or unreadable answer posts nothing.
func (s *Service) postReply(ctx context.Context, h integrations.Integration, threadRootID uuid.UUID, body []byte) error {
	var r Reply
	if len(body) == 0 || json.Unmarshal(body, &r) != nil || r.Body() == "" {
		return nil
	}
	_, err := s.Post(ctx, h, h.ChannelID, chat.NewMessage{Markdown: r.Body(), ThreadRootID: threadRootID})
	return err
}

// outcome records an attempt (egress.Outcome); a webhook that is gone,
// or whose bearer token is for another URL, fails at once: a retry would
// send nothing either.
func (s *Service) outcome(d integrations.Delivery, status int, err error) integrations.Delivery {
	switch {
	case errors.Is(err, integrations.ErrNotFound):
		d.Status, d.NextAttemptAt, d.StatusCode, d.Error = egress.DeliveryFailed, nil, status, "the webhook is gone"
		return d
	case errors.Is(err, integrations.ErrBearerStale):
		d.Status, d.NextAttemptAt, d.StatusCode, d.Error = egress.DeliveryFailed, nil, status, "the bearer token was set for another URL; set it again"
		return d
	}
	d.Attempt = egress.Outcome(s.Retry, d.Attempt, d.CreatedAt, status, err, s.Now())
	return d
}
