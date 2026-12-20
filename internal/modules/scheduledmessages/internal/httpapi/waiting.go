// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// Proposals are the messages the caller's agents propose, as notify lists
// them (Provides.Proposals): the owner sends one as the agent, edited or
// not, or discards it.
type Proposals struct{ h *Handlers }

var _ waiting.Source = Proposals{}

// Proposals is the module's source of what waits for a person.
func (h *Handlers) Proposals() Proposals { return Proposals{h} }

// Kinds implements waiting.Source.
func (Proposals) Kinds() []waiting.Kind { return []waiting.Kind{waiting.KindMessage} }

// Scopes implements waiting.Source: a message is read and sent with
// the scheduled messages' scopes and posted with chat:write.
func (Proposals) Scopes() waiting.Scopes {
	return waiting.Scopes{
		Read:  []string{identity.ScopeScheduleRead},
		Write: []string{identity.ScopeScheduleWrite, identity.ScopeChatWrite},
	}
}

// Waiting implements waiting.Source.
func (s Proposals) Waiting(ctx context.Context, l waiting.Listing) ([]waiting.Proposal, error) {
	var after *module.Key
	if l.After != nil {
		after = &module.Key{At: l.After.At, ID: l.After.ID}
	}
	list, err := s.h.service.Waiting(ctx, l.ChannelID, after, l.Limit)
	if err != nil {
		return nil, err
	}
	out := make([]waiting.Proposal, len(list))
	for i, m := range list {
		out[i] = waitingOf(m)
	}
	return out, nil
}

// Proposal implements waiting.Source.
func (s Proposals) Proposal(ctx context.Context, id uuid.UUID) (waiting.Proposal, bool, error) {
	m, err := s.h.service.Decides(ctx, id)
	if err != nil {
		return waiting.Proposal{}, false, notFoundIsNone(err)
	}
	return waitingOf(m), true, nil
}

// Accept implements waiting.Source: the message is posted as the agent,
// with the owner's edit (a MessageProposalSend).
func (s Proposals) Accept(ctx context.Context, p waiting.Proposal, edits []byte) (any, error) {
	edit, err := api.DecodeAs[api.MessageProposalSend]("MessageProposalSend", edits, scheduledmessages.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	sent, err := s.h.service.Accept(ctx, p.ID, edit.Markdown)
	if err != nil {
		return nil, err
	}
	return s.h.message(ctx, sent), nil
}

// Reject implements waiting.Source: the proposal is discarded.
func (s Proposals) Reject(ctx context.Context, p waiting.Proposal) error {
	return s.h.service.Reject(ctx, p.ID)
}

func waitingOf(m scheduledmessages.Proposal) waiting.Proposal {
	return waiting.Proposal{
		ID: m.ID, Kind: waiting.KindMessage, ProposedBy: m.UserID, ChannelID: m.ChannelID, ThreadRootID: m.ThreadRootID,
		CreatedAt: m.CreatedAt, ExpiresAt: m.CreatedAt.Add(scheduledmessages.ProposalMaxAge), Decidable: true, Details: toProposal(m),
	}
}

// notFoundIsNone is nil for the module's not found: the source keeps no
// such proposal for the caller.
func notFoundIsNone(err error) error {
	if errors.Is(err, scheduledmessages.ErrNotFound) {
		return nil
	}
	return err
}
