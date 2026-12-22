// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares

import (
	"context"
	"encoding/json/v2"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/runtime/v2/batchworker"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// The worker's bounds: a claim leases one delivery for its attempt (a
// request takes at most 10 seconds, the egress client's), and a call
// claims at most deliveryBatch.
const (
	lease         = time.Minute
	deliveryBatch = 20
)

// DeliverDue sends up to deliveryBatch due deliveries, each claimed alone
// with a lease for one attempt (batchworker.DrainLeased), and returns how
// many it took.
func (s *Service) DeliverDue(ctx context.Context) (int, error) {
	claim := func(ctx context.Context, now, until time.Time) (ShareDelivery, bool, error) {
		return s.p.Store.ClaimShareDelivery(ctx, now, until)
	}
	attempt := func(ctx context.Context, d ShareDelivery) attempted {
		d, channelID := s.attemptShare(ctx, d)
		return attempted{d, channelID}
	}
	finish := func(ctx context.Context, claimed ShareDelivery, a attempted, until time.Time) error {
		if egress.Unchanged(claimed.Attempt, a.delivery.Attempt) {
			a.channelID = uuid.UUID{} // a pause that changes nothing seen tells no one
		}
		return s.finishShare(ctx, a.delivery, a.channelID, until)
	}
	return batchworker.DrainLeased(ctx, batchworker.Lease{Duration: lease, Batch: deliveryBatch, Now: s.p.Now}, claim, attempt, finish)
}

// attempted is a delivery with its outcome and its share's channel, zero
// when the share is gone.
type attempted struct {
	delivery  ShareDelivery
	channelID uuid.UUID
}

// finishShare stores the outcome while the lease holds, with an event to
// the share's channel, whose view counts the failed deliveries; a share
// gone has no channel to tell. When the lease ran out and another worker
// took the delivery, that outcome counts.
func (s *Service) finishShare(ctx context.Context, d ShareDelivery, channelID uuid.UUID, lease time.Time) error {
	d.UpdatedAt = s.now()
	store := func(ctx context.Context, tx Store) error { return tx.FinishShareDelivery(ctx, d, lease) }
	if channelID == (uuid.UUID{}) {
		return store(ctx, s.p.Store)
	}
	return s.emit(ctx, channelID, store)
}

// attemptShare sends a delivery once and returns it with its outcome and
// the share's channel, zero when the share is gone.
func (s *Service) attemptShare(ctx context.Context, d ShareDelivery) (ShareDelivery, uuid.UUID) {
	sh, err := s.p.Store.ShareByID(ctx, d.ShareID)
	if err != nil {
		d.Attempt = s.outcome(d.Attempt, d.CreatedAt, 0, err)
		return d, sh.ChannelID
	}
	if !knows(sh, kindEvents[d.Kind]) {
		// Waiting is no attempt: the claim counted one, given back so the
		// retries stay for failures once the other side has updated.
		next := s.now().Add(waitForUpdate)
		d.Attempts, d.Status, d.NextAttemptAt, d.StatusCode, d.Error = d.Attempts-1, egress.DeliveryPending, &next, 0, WaitingForUpdate
		return d, sh.ChannelID
	}
	ev, err := s.eventOf(ctx, sh, d)
	if notFound(err) {
		d.Status, d.NextAttemptAt, d.Error = egress.DeliverySkipped, nil, "nothing to send"
		return d, sh.ChannelID
	}
	if err != nil {
		d.Attempt = s.outcome(d.Attempt, d.CreatedAt, 0, err)
		return d, sh.ChannelID
	}
	resp, err := s.sendEvent(ctx, sh, ev, d.ID)
	if resp.Status == 409 {
		// The other side waits for the thread's first message, or for an
		// update that knows this event's version; a retry may find it.
		d.Attempt = s.outcome(d.Attempt, d.CreatedAt, 0, ErrUnavailable)
		d.StatusCode, d.Error = resp.Status, "the other side asks to send it again later"
		return d, sh.ChannelID
	}
	d.Attempt = s.outcome(d.Attempt, d.CreatedAt, resp.Status, err)
	if d.Status == egress.DeliveryDelivered {
		_ = s.learnVersion(ctx, sh, resp.Body) // a failure is learned again from the next answer
	}
	return d, sh.ChannelID
}

// sendEvent signs ev with the share's secret and POSTs it to the other
// side through the egress client, public https only, in the version both
// sides speak; errUnknownToPeer when the other side's is too old for it.
func (s *Service) sendEvent(ctx context.Context, sh Share, ev shareEvent, deliveryID uuid.UUID) (egress.Response, error) {
	if !knows(sh, ev.Type) {
		return egress.Response{}, errUnknownToPeer
	}
	secret, err := s.shareSecret(ctx, sh)
	if err != nil {
		return egress.Response{}, err
	}
	return s.sendSigned(ctx, sh, secret, ev, deliveryID)
}

// sendSigned is sendEvent with the share's secret at hand.
func (s *Service) sendSigned(ctx context.Context, sh Share, secret string, ev shareEvent, deliveryID uuid.UUID) (egress.Response, error) {
	ev.ID, ev.Version = uuid.NewV7(), spoken(sh)
	event, err := json.Marshal(ev)
	if err != nil {
		return egress.Response{}, err
	}
	body, err := json.Marshal(shareEnvelope{ShareID: sh.PeerShareID, Event: string(event)})
	if err != nil {
		return egress.Response{}, err
	}
	headers, err := egress.Signed(secret, event, s.now, deliveryID.String())
	if err != nil {
		return egress.Response{}, err
	}
	return s.deliver(ctx, egress.Request{URL: sh.PeerURL + eventsPath, Body: body, Headers: headers, Receiver: sh.ID.String()})
}
