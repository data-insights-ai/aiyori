// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// Proposals are what of the workflows waits for the caller, as notify
// lists them (Provides.Proposals): a workflow's questions, each answered
// at its message, and versions whose calls wait for the caller's
// confirmation in a browser session (confirmWorkflow). Neither is
// accepted or rejected there.
type Proposals struct{ h *Handlers }

var _ waiting.Source = Proposals{}

// Proposals is the module's source of what waits for a person.
func (h *Handlers) Proposals() Proposals { return Proposals{h} }

// Kinds implements waiting.Source.
func (Proposals) Kinds() []waiting.Kind {
	return []waiting.Kind{waiting.KindAsk, waiting.KindCallConfirm}
}

// Scopes implements waiting.Source: both are only read here.
func (Proposals) Scopes() waiting.Scopes {
	return waiting.Scopes{Read: []string{identity.ScopeWorkflowRead}}
}

// Waiting implements waiting.Source.
func (s Proposals) Waiting(ctx context.Context, l waiting.Listing) ([]waiting.Proposal, error) {
	var after waiting.Key
	if l.After != nil {
		after = *l.After
	}
	if l.Kind == waiting.KindCallConfirm {
		list, err := s.h.service.Unconfirming(ctx, l.ChannelID, after.At, after.ID, l.Limit)
		return mapped(list, callConfirmWaiting), err
	}
	list, err := s.h.service.Asking(ctx, l.ChannelID, after.At, after.ID, l.Limit)
	return mapped(list, askWaiting), err
}

// Proposal implements waiting.Source.
func (s Proposals) Proposal(ctx context.Context, id uuid.UUID) (waiting.Proposal, bool, error) {
	a, err := s.h.service.Asks(ctx, id)
	if err == nil {
		return askWaiting(a), true, nil
	}
	if !errors.Is(err, workflows.ErrNotFound) {
		return waiting.Proposal{}, false, err
	}
	u, err := s.h.service.UnconfirmedOne(ctx, id)
	if errors.Is(err, workflows.ErrNotFound) {
		return waiting.Proposal{}, false, nil
	}
	if err != nil {
		return waiting.Proposal{}, false, err
	}
	return callConfirmWaiting(u), true, nil
}

// Accept implements waiting.Source; neither kind is decided here.
func (Proposals) Accept(_ context.Context, p waiting.Proposal, _ []byte) (any, error) {
	return nil, fmt.Errorf("%w: a %s is decided %s", workflows.ErrConflict, p.Kind, p.DecidedWhere)
}

// Reject implements waiting.Source, as Accept.
func (Proposals) Reject(_ context.Context, p waiting.Proposal) error {
	return fmt.Errorf("%w: a %s is decided %s", workflows.ErrConflict, p.Kind, p.DecidedWhere)
}

func mapped[T any](list []T, f func(T) waiting.Proposal) []waiting.Proposal {
	out := make([]waiting.Proposal, len(list))
	for i, it := range list {
		out[i] = f(it)
	}
	return out
}

func askWaiting(a workflows.Asked) waiting.Proposal {
	return waiting.Proposal{
		ID: a.MessageID, Kind: waiting.KindAsk, ProposedBy: a.AccountID, ChannelID: a.ChannelID, ThreadRootID: a.ThreadRootID,
		MessageID: a.MessageID, CreatedAt: a.CreatedAt, ExpiresAt: a.ExpiresAt, DecidedWhere: "at its message",
	}
}

func callConfirmWaiting(u workflows.Unconfirmed) waiting.Proposal {
	return waiting.Proposal{
		ID: u.ID, Kind: waiting.KindCallConfirm, ProposedBy: u.AccountID, ChannelID: u.ChannelID, CreatedAt: u.CreatedAt,
		DecidedWhere: "with confirmWorkflow in a browser session",
		Details: api.WorkflowCallConfirmation{
			WorkflowId: types.UUID(u.WorkflowID), Scope: api.WorkflowScope(u.Scope), Name: u.Name, Version: u.Version,
		},
	}
}
