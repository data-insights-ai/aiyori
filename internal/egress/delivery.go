// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package egress

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bds421/rho-kit/resilience/v2/retry"
)

// DeliveryStatus is where a signed delivery stands.
type DeliveryStatus string

// The statuses. Pending deliveries are the queue; skipped ones had nothing
// left to send.
const (
	DeliveryPending   DeliveryStatus = "pending"
	DeliveryDelivered DeliveryStatus = "delivered"
	DeliveryFailed    DeliveryStatus = "failed"
	DeliverySkipped   DeliveryStatus = "skipped"
)

// Attempt is the state of a delivery its queue keeps (a webhook's, a
// command's call, a shared channel's event): its outcome, never its
// content. Each module's delivery embeds it.
type Attempt struct {
	Status   DeliveryStatus
	Attempts int
	// StatusCode is the last answer's HTTP status; 0 when none came.
	StatusCode int
	// Error says why the last attempt failed, without content.
	Error         string
	NextAttemptAt *time.Time
}

// DefaultRetryPolicy tries a delivery six times within about half an hour
// at most: each wait is a random time up to 30 seconds doubling, at most
// an hour ("full jitter", so the deliveries a receiver's outage held back
// do not all come back at once), or what the receiver's Retry-After asks
// for.
var DefaultRetryPolicy = retry.Policy{MaxRetries: 5, BaseDelay: 30 * time.Second, MaxDelay: time.Hour, Factor: 2, FullJitter: true}

// Outcome records an attempt the claim counted (a.Attempts) of a delivery
// created at created: delivered when err is nil; put back uncounted, after
// Pause, when its receiver is paused (ErrReceiverDown), until the delivery
// is MaxPausedAge old, then failed; else retried after the wait rho-kit's
// retry.Policy.AfterHTTP gives (the receiver's Retry-After of a
// retry.StatusError in err, at most p.MaxDelay, or p's backoff), or failed
// for good on a 4xx answer other than 408 and 429 or no tries left. A
// refused address is retried like no answer, so that a non-admin cannot
// tell the two apart by status, attempts or next attempt either (Plain);
// the guard refuses before any connection, so the retries cost nothing.
func Outcome(p retry.Policy, a Attempt, created time.Time, status int, err error, now time.Time) Attempt {
	a.StatusCode = status
	if err == nil {
		a.Status, a.NextAttemptAt, a.Error = DeliveryDelivered, nil, ""
		return a
	}
	a.Error = Failure(status, err)
	if errors.Is(err, ErrReceiverDown) {
		return paused(a, created, now)
	}
	delay, again := p.AfterHTTP(a.Attempts, status, err)
	if !again {
		a.Status, a.NextAttemptAt = DeliveryFailed, nil
		return a
	}
	next := now.Add(delay)
	a.Status, a.NextAttemptAt = DeliveryPending, &next
	return a
}

// The failures a non-admin reads alike (Attempt.Plain).
const (
	failRefused     = "address refused by the egress rules"
	failTimeout     = "timeout"
	failNoAnswer    = "no answer"
	failUndelivered = "could not deliver"
)

// Failure says what went wrong without content: the status, a refused
// address, or that the service did not answer.
func Failure(status int, err error) string {
	switch {
	case errors.Is(err, ErrBlocked):
		return failRefused
	case errors.Is(err, ErrReceiverDown):
		return "the receiver failed its last calls; waiting"
	case status != 0:
		return fmt.Sprintf("status %d", status)
	case errors.Is(err, context.DeadlineExceeded):
		return failTimeout
	}
	return failNoAnswer
}

// Plain is a as someone who is no admin reads it: a refused address, a
// timeout and no answer all read "could not deliver", so a channel owner
// cannot tell from the delivery log which internal names resolve (ADR
// 0013). Admins and the logs keep the precise reason.
func (a Attempt) Plain() Attempt {
	switch a.Error {
	case failRefused, failTimeout, failNoAnswer:
		a.Error = failUndelivered
	}
	return a
}

// ErrStatus: the receiver answered a signed delivery outside 2xx.
var ErrStatus = errors.New("egress: the answer is not 2xx")

// Accepted is a signed delivery's answer, ErrStatus with a
// retry.StatusError carrying its status and Retry-After when it is
// outside 2xx, which Outcome retries or fails by its status.
func Accepted(resp Response, err error) (Response, error) {
	if err != nil {
		return resp, err
	}
	if resp.Status < 200 || resp.Status > 299 {
		return resp, fmt.Errorf("%w: %w", ErrStatus, &retry.StatusError{Status: resp.Status, RetryAfter: resp.RetryAfter})
	}
	return resp, nil
}
