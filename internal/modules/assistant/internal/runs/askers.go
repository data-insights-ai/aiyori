// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ErrAskerGone says the API key a person asked with was revoked or ran
// out, or they may no longer sign in: what they asked for does not run.
var ErrAskerGone = errors.New("assistant: the key that asked is revoked")

// Asker rebuilds the person who asked for work with the API key they
// asked with (chat.AnswerJob.KeyID), so the work does no more than that
// key may (ADR 0009). ok is false for a request without a key, from a
// browser session, which keeps the person's account as before.
func Asker(ctx context.Context, callers Callers, userID, keyID uuid.UUID) (p identity.Principal, ok bool, err error) {
	if keyID == (uuid.UUID{}) {
		return identity.Principal{}, false, nil
	}
	if callers == nil {
		return identity.Principal{}, false, fmt.Errorf("%w: nobody rebuilds the key", ErrAskerGone)
	}
	p, err = callers.PrincipalOf(ctx, userID, keyID)
	if errors.Is(err, identity.ErrUnauthenticated) || errors.Is(err, identity.ErrNotFound) {
		return identity.Principal{}, false, fmt.Errorf("%w: %w", ErrAskerGone, err)
	}
	return p, err == nil, err
}

// AskerOf is Asker for j. A step no person asked (Wake.Unowned: a
// workspace workflow's, for its own account, which is a member of every
// channel its label is on) is the account rebuilt and held to the channel
// that pays it, as its run is, and counts as keyed, so every tool and
// read honors that limit (docs/explanation/workflows.md, "Identity").
func AskerOf(ctx context.Context, callers Callers, j chat.AnswerJob) (identity.Principal, bool, error) {
	if j.Wake == nil || !j.Wake.Unowned {
		return Asker(ctx, callers, j.RequestedBy, j.KeyID)
	}
	if callers == nil {
		return identity.Principal{}, false, fmt.Errorf("%w: nobody rebuilds the account", ErrAskerGone)
	}
	p, err := callers.PrincipalOf(ctx, j.RequestedBy, uuid.UUID{})
	if errors.Is(err, identity.ErrUnauthenticated) || errors.Is(err, identity.ErrNotFound) {
		return identity.Principal{}, false, fmt.Errorf("%w: %w", ErrAskerGone, err)
	}
	if err != nil {
		return identity.Principal{}, false, err
	}
	p.Channels = []uuid.UUID{j.Wake.BilledChannelID}
	return p, true, nil
}

// AskerDoing checks that the person who asked for j may take scope now:
// always in a browser session, with a key only when it has scope
// (identity.ErrForbidden), and not once the key is revoked or ran out
// (ErrAskerGone).
func AskerDoing(ctx context.Context, callers Callers, j chat.AnswerJob, scope string) error {
	asker, keyed, err := AskerOf(ctx, callers, j)
	if err != nil || !keyed {
		return err
	}
	_, err = asker.Doing(scope)
	return err
}
