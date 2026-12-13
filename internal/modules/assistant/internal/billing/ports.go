// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package billing

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Spend keeps what each key, and each person on an organization key,
// spent in a month, so a call is checked without summing the runs;
// internal/modules/assistant/internal/redis implements it in Redis.
type Spend interface {
	// Spent is what account spent; on a miss it is load's answer, kept for
	// the calls after.
	Spent(ctx context.Context, account string, load func(context.Context) (Micros, error)) (Micros, error)
	// Add counts cost to account while it is kept; one that is not is
	// loaded again from the runs by its next Spent.
	Add(ctx context.Context, account string, cost Micros) error
}

// Announced is what the api knows of the configured fallback key: the
// work role, which holds the key, announces its provider while it runs
// (internal/modules/assistant/internal/redis), so the api lists that provider's models as
// paid without holding the key.
type Announced interface {
	// FallbackProvider is the provider of the announced fallback key, ""
	// for none.
	FallbackProvider(ctx context.Context) (string, error)
}

// Sealer seals keys at rest, each bound to its record; rho-kit's
// envelope.Box answers it.
type Sealer interface {
	Seal(ctx context.Context, plain []byte, binding ...string) ([]byte, error)
	Open(ctx context.Context, sealed []byte, binding ...string) ([]byte, error)
}

// Channels tells the caller's role in a channel; chat.Service answers it
// as the caller, so a channel they may not read is chat.ErrNotFound.
type Channels interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
}

// Pauses ends observers' pauses for billing (chat.Service answers it):
// a change that could pay for a channel lets its observer read again.
// Zero ids name any channel or observer.
type Pauses interface {
	LiftBillingPauses(ctx context.Context, channelID, observerID uuid.UUID) error
}

// Audit records changes of keys, limits and the policy.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}
