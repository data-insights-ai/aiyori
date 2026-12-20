// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// ListProposals implements api.StrictServerInterface.
func (h *Handlers) ListProposals(ctx context.Context, r api.ListProposalsRequestObject) (api.ListProposalsResponseObject, error) {
	f := waiting.Filter{Kind: waiting.Kind(maybe.Value(r.Params.Kind)), ChannelID: uuid.UUID(maybe.Value(r.Params.ChannelId))}
	page, err := h.parts.Waiting.List(ctx, f, maybe.Value(r.Params.Cursor), maybe.Value(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	out := api.ListProposals200JSONResponse{Items: make([]api.Proposal, len(page.Items))}
	for i, p := range page.Items {
		if out.Items[i], err = toProposal(p); err != nil {
			return nil, err
		}
	}
	if page.Next != "" {
		out.NextCursor = &page.Next
	}
	return out, nil
}

// GetProposal implements api.StrictServerInterface.
func (h *Handlers) GetProposal(ctx context.Context, r api.GetProposalRequestObject) (api.GetProposalResponseObject, error) {
	p, err := h.parts.Waiting.Get(ctx, uuid.UUID(r.ProposalId))
	if err != nil {
		return nil, err
	}
	out, err := toProposal(p)
	return api.GetProposal200JSONResponse(out), err
}

// AcceptProposal implements api.StrictServerInterface.
func (h *Handlers) AcceptProposal(ctx context.Context, r api.AcceptProposalRequestObject) (api.AcceptProposalResponseObject, error) {
	var edits []byte
	if r.Body != nil && r.Body.Edits != nil {
		var err error
		if edits, err = json.Marshal(*r.Body.Edits); err != nil {
			return nil, err
		}
	}
	kind, made, err := h.parts.Waiting.Accept(ctx, uuid.UUID(r.ProposalId), edits)
	if refused, ok := errors.AsType[*waiting.Refused](err); ok {
		problem := api.ProblemUnprocessable.Problem(ctx, refused.Detail)
		body := api.ProposalRefusedApplicationProblemPlusJSONResponse{
			Type: problem.Type, Title: problem.Title, Status: problem.Status, Detail: problem.Detail, Instance: problem.Instance,
			Reason: optionalText(refused.Reason), Where: optionalText(refused.Where),
		}
		return api.AcceptProposal422ApplicationProblemPlusJSONResponse{ProposalRefusedApplicationProblemPlusJSONResponse: body}, nil
	}
	if err != nil {
		return nil, err
	}
	details, err := detailsOf(made)
	return api.AcceptProposal200JSONResponse{Kind: string(kind), Details: details}, err
}

// RejectProposal implements api.StrictServerInterface.
func (h *Handlers) RejectProposal(ctx context.Context, r api.RejectProposalRequestObject) (api.RejectProposalResponseObject, error) {
	if err := h.parts.Waiting.Reject(ctx, uuid.UUID(r.ProposalId)); err != nil {
		return nil, err
	}
	return api.RejectProposal204Response{}, nil
}

func toProposal(p waiting.Proposal) (api.Proposal, error) {
	details, err := detailsOf(p.Details)
	out := api.Proposal{
		Id: types.UUID(p.ID), Kind: string(p.Kind), ProposedBy: types.UUID(p.ProposedBy), CreatedAt: p.CreatedAt,
		ExpiresAt: optionalTime(p.ExpiresAt), Decidable: p.Decidable, Details: details,
		ChannelId: optional(p.ChannelID), ThreadRootId: optional(p.ThreadRootID), MessageId: optional(p.MessageID),
	}
	return out, err
}

// detailsOf is a module's description in the API's form as the object the
// contract's details hold.
func detailsOf(v any) (map[string]any, error) {
	out := map[string]any{}
	if v == nil {
		return out, nil
	}
	raw, err := json.Marshal(v)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err != nil {
		return nil, fmt.Errorf("describe a proposal: %w", err)
	}
	return out, nil
}

func optionalText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
