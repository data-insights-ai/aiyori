// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// Proposals are the first writes of workflows that propose, which wait for
// a person (listProposals).
type Proposals struct{ s *datasets.Service }

var _ waiting.Source = Proposals{}

// NewProposals is the module's source of what waits for a person.
func NewProposals(s *datasets.Service) Proposals { return Proposals{s} }

// Kinds implements waiting.Source.
func (Proposals) Kinds() []waiting.Kind { return []waiting.Kind{waiting.KindDataSetWrite} }

// Scopes implements waiting.Source.
func (Proposals) Scopes() waiting.Scopes {
	return waiting.Scopes{Read: []string{identity.ScopeDatasetsRead}, Write: []string{identity.ScopeDatasetsWrite}}
}

// Waiting implements waiting.Source.
func (p Proposals) Waiting(ctx context.Context, l waiting.Listing) ([]waiting.Proposal, error) {
	var after waiting.Key
	if l.After != nil {
		after = *l.After
	}
	writes, err := p.s.WaitingWrites(ctx, l.ChannelID, after.At, after.ID, l.Limit)
	if err != nil {
		return nil, err
	}
	out := make([]waiting.Proposal, len(writes))
	for i, w := range writes {
		out[i] = toProposal(w)
	}
	return out, nil
}

// Proposal implements waiting.Source.
func (p Proposals) Proposal(ctx context.Context, id uuid.UUID) (waiting.Proposal, bool, error) {
	w, err := p.s.WaitingWrite(ctx, id)
	if errors.Is(err, datasets.ErrNotFound) {
		return waiting.Proposal{}, false, nil
	}
	return toProposal(w), err == nil, err
}

// Accept implements waiting.Source: the workflow writes it, and later ones
// of the same columns go through. It takes no edits.
func (p Proposals) Accept(ctx context.Context, w waiting.Proposal, _ []byte) (any, error) {
	if err := p.s.Decide(ctx, w.ID, true); err != nil {
		return nil, err
	}
	return w.Details, nil
}

// Reject implements waiting.Source: the workflow's step fails.
func (p Proposals) Reject(ctx context.Context, w waiting.Proposal) error {
	return p.s.Decide(ctx, w.ID, false)
}

func cellsOf(rows []datasets.Cells) []api.DataSetCells {
	out := make([]api.DataSetCells, len(rows))
	for i, r := range rows {
		out[i] = api.DataSetCells(r)
	}
	return out
}

func toProposal(w datasets.Waiting) waiting.Proposal {
	return waiting.Proposal{
		ID: w.ID, Kind: waiting.KindDataSetWrite, ProposedBy: w.By, ChannelID: w.ChannelID, CreatedAt: w.At, Decidable: true,
		Details: api.DataSetWriteProposal{
			DataSetId: types.UUID(w.DataSetID), Name: w.Name, WorkflowId: types.UUID(w.WorkflowID), Rows: cellsOf(w.Rows), RowCount: w.Count,
		},
	}
}
