// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// Proposals are the proposed entries of the records of the channels the
// caller may post in, as notify lists them (Provides.Proposals): a person
// there accepts one, with edits, or rejects it.
type Proposals struct{ h *Handlers }

var _ waiting.Source = Proposals{}

// Proposals is the module's source of what waits for a person.
func (h *Handlers) Proposals() Proposals { return Proposals{h} }

// Kinds implements waiting.Source.
func (Proposals) Kinds() []waiting.Kind { return []waiting.Kind{waiting.KindRecordEntry} }

// Scopes implements waiting.Source.
func (Proposals) Scopes() waiting.Scopes {
	return waiting.Scopes{Read: []string{identity.ScopeMemoryRead}, Write: []string{identity.ScopeMemoryWrite}}
}

// Waiting implements waiting.Source.
func (s Proposals) Waiting(ctx context.Context, l waiting.Listing) ([]waiting.Proposal, error) {
	var after waiting.Key
	if l.After != nil {
		after = *l.After
	}
	entries, err := s.h.record.Waiting(ctx, l.ChannelID, after.At, after.ID, l.Limit)
	if err != nil {
		return nil, err
	}
	out := make([]waiting.Proposal, len(entries))
	for i, e := range entries {
		out[i] = entryWaiting(e)
	}
	return out, nil
}

// Proposal implements waiting.Source.
func (s Proposals) Proposal(ctx context.Context, id uuid.UUID) (waiting.Proposal, bool, error) {
	e, err := s.h.record.Decides(ctx, id)
	if errors.Is(err, memory.ErrNotFound) {
		return waiting.Proposal{}, false, nil
	}
	if err != nil {
		return waiting.Proposal{}, false, err
	}
	return entryWaiting(e), true, nil
}

// Accept implements waiting.Source: the entry counts, with the caller's
// edits (a ChannelEntryConfirmation).
func (s Proposals) Accept(ctx context.Context, p waiting.Proposal, edits []byte) (any, error) {
	b, err := api.DecodeAs[api.ChannelEntryConfirmation]("ChannelEntryConfirmation", edits, memory.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	e, err := s.h.record.Accept(ctx, p.ID, memory.Change{Text: b.Text, OwnerID: optionalPtr(b.OwnerId), DueAt: b.DueAt})
	if err != nil {
		return nil, err
	}
	return toEntry(e), nil
}

// Reject implements waiting.Source: the proposal is removed.
func (s Proposals) Reject(ctx context.Context, p waiting.Proposal) error {
	return s.h.record.Reject(ctx, p.ID)
}

func entryWaiting(e memory.Entry) waiting.Proposal {
	return waiting.Proposal{
		ID: e.ID, Kind: waiting.KindRecordEntry, ProposedBy: e.ProposedBy, ChannelID: e.ChannelID, MessageID: e.MessageID,
		CreatedAt: e.CreatedAt, Decidable: true, Details: toEntry(e),
	}
}
