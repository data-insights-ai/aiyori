// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package envelopes is the webhooks' side of the invocations module
// (docs/explanation/agents.md, "The runtime" and step 3): a delivery to a
// member service account
// logged as an invocation, an external agent's envelope with a fresh
// token of its read handle, an integration's firing logged as a call of
// its account, and the ends of those calls.
package envelopes

import (
	"context"
	"io"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/limits"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

// Store logs the webhooks' calls and gives an envelope its handle.
type Store interface {
	OpenInvocation(ctx context.Context, i calllog.Invocation) error
	// Invocation is the invocation of id; refusals.ErrNotFound for none.
	Invocation(ctx context.Context, id uuid.UUID) (calllog.Invocation, error)
	// OpenExternalOf are the open invocations without membership of
	// external agents that the message asked, oldest first.
	OpenExternalOf(ctx context.Context, message uuid.UUID) ([]calllog.Invocation, error)
	// HandleOf is the invocation's handle; false for none.
	HandleOf(ctx context.Context, invocation uuid.UUID) (handles.Handle, bool, error)
	// RetokenHandle gives the invocation's handle that has not ended the
	// token hash; false when it has none or it ended.
	RetokenHandle(ctx context.Context, invocation uuid.UUID, hash []byte) (bool, error)
	// CloseLapsed closes as timedOut the open external invocations whose
	// handle ended or expired by at.
	CloseLapsed(ctx context.Context, at time.Time) ([]uuid.UUID, error)
	// CloseOpenOf closes every open invocation of agent with outcome at
	// at and says how many.
	CloseOpenOf(ctx context.Context, agent uuid.UUID, outcome calllog.Outcome, at time.Time) (int, error)
}

// Kinds tell the accounts' kinds (identity): a command's asker that is no
// person asks at an agent's depth.
type Kinds interface {
	Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
}

// Ports are what the webhooks' side needs, of the module's other parts
// too.
type Ports struct {
	Store Store
	// Describe is a service account's runtime and the host an external
	// one's webhook sends to.
	Describe func(ctx context.Context, agent uuid.UUID) (runtime.Runtime, string, error)
	// Depth is the depth of a message of author in channel: 0 for a
	// person's, else what its open calls there give.
	Depth func(ctx context.Context, author uuid.UUID, byAgent bool, channel uuid.UUID) (int, error)
	// End ends the read handles e scopes and closes their calls.
	End func(ctx context.Context, e handles.Event) (int, error)
	// Close closes an open invocation with outcome and ends its handle.
	Close func(ctx context.Context, id uuid.UUID, outcome calllog.Outcome) error
	// Kinds are identity's; without them a command fails.
	Kinds  Kinds
	Caps   limits.Caps
	Random io.Reader
	Now    func() time.Time
}

// Service is the webhooks' side.
type Service struct {
	p Ports
}

// New returns the webhooks' side on p.
func New(p Ports) *Service { return &Service{p: p} }
