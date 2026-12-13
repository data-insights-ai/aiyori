// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/runtime/v2/concurrency"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// follower reads an answer through getMessage until it settles. The
// browser follows answers by their realtime events (identifiers only);
// an outside client has no Centrifuge connection, and Centrifuge offers
// the api no subscriber of its own, so the endpoint reads the answer for
// it, first after every, then less often up to maxEvery. Its slots hold at
// most so many follows at once, and so many of one API key.
type follower struct {
	ops             ops
	every, maxEvery time.Duration
	slots           *concurrency.KeyedSlots[uuid.UUID]
}

func newFollower(o ops, every, maxEvery time.Duration, most, perKey int) *follower {
	return &follower{ops: o, every: every, maxEvery: maxEvery, slots: concurrency.NewKeyedSlots[uuid.UUID](most, perKey)}
}

// errBusy says too many answers are followed at once, in all or for the
// key. It comes before anything is posted or decided, so the client may
// send the same request again.
var errBusy = errors.New("agents: too many answers are followed at once; nothing was posted, try again shortly")

// take holds a follow for the caller's key, or refuses with errBusy. A
// request takes it before it posts or decides anything, so a refusal
// leaves nothing behind that a retry would repeat.
func (f *follower) take(ctx context.Context) (release func(), err error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	release, ok := f.slots.TryAcquire(p.KeyID)
	if !ok {
		return nil, errBusy
	}
	return release, nil
}

// follow reads reply until it settles or ctx ends, calling seen with the
// first read and each whose text or state changed; the caller holds a
// follow (take). It returns the last read; a ctx that ended is no error,
// the answer is then as it was.
func (f *follower) follow(ctx context.Context, reply api.Message, seen func(api.Message) error) (api.Message, error) {
	if err := seen(reply); err != nil {
		return reply, err
	}
	if done, err := f.settled(ctx, reply); err != nil || done {
		return reply, err
	}
	last, wait := reply, f.every
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return last, nil
		case <-timer.C:
		}
		m, err := f.ops.message(ctx, reply.Id.String())
		if err != nil {
			if ctx.Err() != nil {
				return last, nil
			}
			return last, err
		}
		wait = min(wait*2, f.maxEvery)
		if changed(last, m) {
			if err := seen(m); err != nil {
				return m, err
			}
			wait = f.every
		}
		last = m
		if done, err := f.settled(ctx, m); err != nil || done {
			return m, err
		}
		timer.Reset(wait)
	}
}

// settled says an answer needs nothing more from Aiyori to be told: it
// closed, or it waits for a confirmation that is pending. An answer whose
// confirmation was just decided still reads as waiting until its job
// takes the decision, so it is followed on.
func (f *follower) settled(ctx context.Context, m api.Message) (bool, error) {
	if !settled(m) {
		return false, nil
	}
	if m.Answer == nil || m.Answer.State != api.AnswerStateWaiting {
		return true, nil
	}
	c, err := pending(ctx, f.ops, m)
	return c != nil, err
}

func changed(a, b api.Message) bool {
	if a.Markdown != b.Markdown || (a.Answer == nil) != (b.Answer == nil) {
		return true
	}
	return a.Answer != nil && (a.Answer.State != b.Answer.State || !samePtr(a.Answer.WaitingFor, b.Answer.WaitingFor))
}

func samePtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
