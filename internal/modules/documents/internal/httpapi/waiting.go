// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/deciding"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// Proposals are the edits automation suggests in the documents of the
// conversations the caller may post in, as notify lists them
// (Provides.Proposals).
type Proposals struct{ h *Handlers }

var _ waiting.Source = Proposals{}

// Proposals is the module's source of what waits for a person.
func (h *Handlers) Proposals() Proposals { return Proposals{h} }

// Kinds implements waiting.Source.
func (Proposals) Kinds() []waiting.Kind { return []waiting.Kind{waiting.KindDocumentEdit} }

// Scopes implements waiting.Source.
func (Proposals) Scopes() waiting.Scopes {
	return waiting.Scopes{Read: []string{identity.ScopeChannelDocumentsRead}, Write: []string{identity.ScopeChannelDocumentsWrite}}
}

// Waiting implements waiting.Source.
func (s Proposals) Waiting(ctx context.Context, l waiting.Listing) ([]waiting.Proposal, error) {
	after := deciding.Key{ChannelID: l.ChannelID}
	if l.After != nil {
		after.At, after.ID = l.After.At, l.After.ID
	}
	edits, err := s.h.service.Waiting(ctx, after, l.Limit)
	if err != nil {
		return nil, err
	}
	out := make([]waiting.Proposal, len(edits))
	for i, e := range edits {
		out[i] = editWaiting(e.EditView, e.Document)
	}
	return out, nil
}

// Proposal implements waiting.Source.
func (s Proposals) Proposal(ctx context.Context, id uuid.UUID) (waiting.Proposal, bool, error) {
	e, d, err := s.h.service.Suggestion(ctx, id)
	if errors.Is(err, documents.ErrNotFound) {
		return waiting.Proposal{}, false, nil
	}
	if err != nil {
		return waiting.Proposal{}, false, err
	}
	return editWaiting(e, d), true, nil
}

func editWaiting(e documents.EditView, d documents.Document) waiting.Proposal {
	return waiting.Proposal{
		ID: e.ID, Kind: waiting.KindDocumentEdit, ProposedBy: e.By, ChannelID: e.ChannelID, MessageID: d.MessageID, CreatedAt: e.At, Decidable: true,
		Details: api.DocumentEditProposal{DocumentId: types.UUID(d.ID), Title: d.Title, Edit: toEdit(e)},
	}
}

// Accept implements waiting.Source: the edit is in effect. It takes what
// the caller saw and no changes of theirs, who edits the document itself.
func (s Proposals) Accept(ctx context.Context, p waiting.Proposal, edits []byte) (any, error) {
	if edits == nil {
		edits = []byte("{}") // refused for the digest it lacks
	}
	seen, err := api.DecodeAs[api.DocumentEditAcceptance]("DocumentEditAcceptance", edits, documents.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	d, err := s.h.service.Accept(ctx, p.ID, seen.Digest)
	if err != nil {
		return nil, err
	}
	return toDocument(d), nil
}

// Reject implements waiting.Source: the suggestion is removed.
func (s Proposals) Reject(ctx context.Context, p waiting.Proposal) error {
	return s.h.service.Reject(ctx, p.ID)
}
