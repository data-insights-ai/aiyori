// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package egress

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/bds421/rho-kit/resilience/v2/circuitbreaker"
	"github.com/bds421/rho-kit/security/v2/netutil"
)

// A receiver of signed deliveries (a webhook's or command's integration,
// a shared channel's peer) that failed receiverFailures times in a row is
// not called for receiverPause: its deliveries wait, without using up an
// attempt (Outcome), instead of each waiting out a timeout, and it is not
// flooded when it comes back. A receiver is its owner and its URL, never
// the bare host: one person's failing webhook to a shared host (a chat
// service, a gateway, a federation peer) pauses no one else's.
// maxReceivers bounds the breakers each client keeps.
const (
	receiverFailures = 5
	receiverPause    = time.Minute
	maxReceivers     = 1024
	// receiverSlow: an answer that takes half of RequestTimeout counts as a
	// failure too. A receiver that answers every call just before the
	// timeout holds a delivery lane as long as one that never answers, and
	// with it the deliveries of every other webhook waiting for that lane.
	receiverSlow = RequestTimeout / 2
)

// ErrReceiverDown: the receiver failed its last calls, and this one was
// not sent; Outcome puts the delivery back without counting the attempt.
var ErrReceiverDown = errors.New("egress: the receiver is down")

// receiverBreaker is rho-kit's breaker per receiver for the clients Send
// uses: a 408 or 5xx answer, no answer and an answer slower than slow
// count as a failure; a 429, a refused address and a canceled call do not.
func receiverBreaker(slow time.Duration) netutil.EgressOption {
	return netutil.WithEgressBreaker(netutil.EgressBreaker{
		Threshold: receiverFailures, Cooldown: receiverPause, MaxHosts: maxReceivers, Key: receiverKey, Slow: slow,
	})
}

// ownerKey carries Request.Receiver in the context of Send's request.
type ownerKey struct{}

// withReceiver marks ctx as a call to owner's receiver.
func withReceiver(ctx context.Context, owner string) context.Context {
	return context.WithValue(ctx, ownerKey{}, owner)
}

// receiverKey is the breaker of req: its owner and URL; none without an
// owner (a call a person waits for once).
func receiverKey(req *http.Request) string {
	owner, _ := req.Context().Value(ownerKey{}).(string)
	if owner == "" {
		return ""
	}
	return owner + " " + req.URL.String()
}

// MaxPausedAge is how long a delivery waits for a receiver that stays
// down: one older than a day fails, as one whose tries are used up
// (deploy/OPERATIONS.md, "Outbound connections").
const MaxPausedAge = 24 * time.Hour

// Pause is the wait of a delivery its paused receiver did not get: about
// the breaker's pause, spread over half of it to one and a half, so the
// deliveries a pause held back do not come back at once.
func Pause() time.Duration {
	return receiverPause/2 + rand.N(receiverPause) //nolint:gosec // a spread of retries, no secret
}

// paused gives back the attempt the claim counted, so a pause alone never
// uses up a delivery's tries, and waits a Pause; a delivery MaxPausedAge
// old fails instead.
func paused(a Attempt, created, now time.Time) Attempt {
	a.Attempts = max(a.Attempts-1, 0)
	if now.Sub(created) >= MaxPausedAge {
		a.Status, a.NextAttemptAt, a.Error = DeliveryFailed, nil, "the receiver stayed down for a day"
		return a
	}
	next := now.Add(Pause())
	a.Status, a.NextAttemptAt = DeliveryPending, &next
	return a
}

// Unchanged reports whether out, the outcome of claimed, shows what
// claimed showed before its claim: a pause that changes nothing a person
// sees, which needs no event.
func Unchanged(claimed, out Attempt) bool {
	return out.Status == claimed.Status && out.Attempts == claimed.Attempts-1 &&
		out.StatusCode == claimed.StatusCode && out.Error == claimed.Error
}

// refusalBreaker pauses a receiver whose address the guard refused its
// last receiverFailures calls, for receiverPause, as receiverBreaker
// pauses one that does not answer. rho-kit's breaker never counts a
// refusal (it says nothing of the host), but a delivery log that showed a
// pause for an unreachable name and none for a refused internal address
// would tell a channel owner which internal names exist (Attempt.Plain).
// It goes once rho-kit's breaker can count a refusal:
// https://github.com/bds421/rho-kit/issues/173.
func refusalBreaker() *circuitbreaker.Keyed {
	return circuitbreaker.NewKeyed(receiverFailures, receiverPause, maxReceivers)
}

// refused runs call through the refusal breaker of receiver's url: only a
// refusal counts against it, any other end of the call for it. Without a
// receiver it runs call alone. An open breaker answers
// netutil.ErrEgressHostDown, as the receiver breaker does.
func (c *Client) refused(ctx context.Context, receiver, url string, call func() error) error {
	if receiver == "" {
		return call()
	}
	var (
		err error
		ran bool
	)
	open := c.refusals.ExecuteCtx(ctx, receiver+" "+url, func(context.Context) error {
		ran = true
		err = call()
		if errors.Is(err, netutil.ErrEgressRefused) {
			return err
		}
		return nil
	})
	switch {
	case errors.Is(open, circuitbreaker.ErrCircuitOpen) && !ran:
		return netutil.ErrEgressHostDown
	case !ran:
		// The breaker did not call (ctx ended before): its error is the
		// call's, never a nil without an answer.
		return open
	}
	return err
}
