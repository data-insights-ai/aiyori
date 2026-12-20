// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// Proposals are the workflows' questions that wait for the caller, as
// notify lists them (Provides.Proposals): each is answered at its
// message, never accepted or rejected.
type Proposals struct{ h *Handlers }

var _ waiting.Source = Proposals{}

// Proposals is the module's source of what waits for a person.
func (h *Handlers) Proposals() Proposals { return Proposals{h} }

// Kinds implements waiting.Source.
func (Proposals) Kinds() []waiting.Kind { return []waiting.Kind{waiting.KindAsk} }

// Scopes implements waiting.Source: an ask is only read here.
func (Proposals) Scopes() waiting.Scopes {
	return waiting.Scopes{Read: []string{identity.ScopeWorkflowRead}}
}

// Waiting implements waiting.Source.
func (s Proposals) Waiting(ctx context.Context, l waiting.Listing) ([]waiting.Proposal, error) {
	var after waiting.Key
	if l.After != nil {
		after = *l.After
	}
	list, err := s.h.service.Asking(ctx, l.ChannelID, after.At, after.ID, l.Limit)
	if err != nil {
		return nil, err
	}
	out := make([]waiting.Proposal, len(list))
	for i, a := range list {
		out[i] = askWaiting(a)
	}
	return out, nil
}

// Proposal implements waiting.Source.
func (s Proposals) Proposal(ctx context.Context, id uuid.UUID) (waiting.Proposal, bool, error) {
	a, err := s.h.service.Asks(ctx, id)
	if errors.Is(err, workflows.ErrNotFound) {
		return waiting.Proposal{}, false, nil
	}
	if err != nil {
		return waiting.Proposal{}, false, err
	}
	return askWaiting(a), true, nil
}

// Accept implements waiting.Source; a question is answered at its message.
func (Proposals) Accept(context.Context, waiting.Proposal, []byte) (any, error) {
	return nil, fmt.Errorf("%w: a workflow's question is answered at its message", workflows.ErrConflict)
}

// Reject implements waiting.Source, as Accept.
func (Proposals) Reject(context.Context, waiting.Proposal) error {
	return fmt.Errorf("%w: a workflow's question is answered at its message", workflows.ErrConflict)
}

func askWaiting(a workflows.Asked) waiting.Proposal {
	return waiting.Proposal{
		ID: a.MessageID, Kind: waiting.KindAsk, ProposedBy: a.AccountID, ChannelID: a.ChannelID, ThreadRootID: a.ThreadRootID,
		MessageID: a.MessageID, CreatedAt: a.CreatedAt, ExpiresAt: a.ExpiresAt,
	}
}
