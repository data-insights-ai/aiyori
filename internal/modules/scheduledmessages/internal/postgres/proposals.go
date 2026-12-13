// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/internal/postgres/gen"
)

// InsertProposal implements scheduledmessages.Store.
func (s *Store) InsertProposal(ctx context.Context, m scheduledmessages.Proposal) error {
	return s.q(ctx).InsertProposal(ctx, gen.InsertProposalParams{
		ID: m.ID, UserID: m.UserID, OwnerID: m.OwnerID, KeyID: idPtr(m.KeyID), ChannelID: m.ChannelID,
		ThreadRootID: idPtr(m.ThreadRootID), Markdown: m.Markdown, CreatedAt: m.CreatedAt,
	})
}

// Proposal implements scheduledmessages.Store.
func (s *Store) Proposal(ctx context.Context, userID, id uuid.UUID) (scheduledmessages.Proposal, error) {
	row, err := s.q(ctx).Proposal(ctx, gen.ProposalParams{ID: id, UserID: userID})
	return toProposal(row), mapErr(err)
}

// ProposalForUpdate implements scheduledmessages.Store.
func (s *Store) ProposalForUpdate(ctx context.Context, userID, id uuid.UUID) (scheduledmessages.Proposal, error) {
	row, err := s.q(ctx).ProposalForUpdate(ctx, gen.ProposalForUpdateParams{ID: id, UserID: userID})
	return toProposal(row), mapErr(err)
}

// DeleteProposal implements scheduledmessages.Store.
func (s *Store) DeleteProposal(ctx context.Context, id uuid.UUID) error {
	return s.q(ctx).DeleteProposal(ctx, id)
}

// ClaimProposal implements scheduledmessages.Store.
func (s *Store) ClaimProposal(
	ctx context.Context, ownerID, id uuid.UUID, lease time.Duration, newID uuid.UUID, edited bool,
) (scheduledmessages.Proposal, bool, error) {
	row, err := s.q(ctx).ClaimProposal(ctx, gen.ClaimProposalParams{
		ProposalID: id, OwnerID: ownerID, NewID: newID, Edited: edited, LeaseSeconds: lease.Seconds(),
	})
	if err != nil {
		return scheduledmessages.Proposal{}, false, mapErr(err)
	}
	return toProposal(gen.ScheduledmessagesProposal{
		ID: row.ID, UserID: row.UserID, OwnerID: row.OwnerID, KeyID: row.KeyID, ChannelID: row.ChannelID, ThreadRootID: row.ThreadRootID,
		Markdown: row.Markdown, CreatedAt: row.CreatedAt, MessageID: row.MessageID, ClaimedUntil: row.ClaimedUntil, Edited: row.Edited,
	}), row.OpenRetry, nil
}

// RenewProposalID implements scheduledmessages.Store.
func (s *Store) RenewProposalID(ctx context.Context, id, oldID, newID uuid.UUID, edited bool) error {
	return s.q(ctx).RenewProposalID(ctx, gen.RenewProposalIDParams{ID: id, OldID: &oldID, NewID: &newID, Edited: edited})
}

// ReleaseProposal implements scheduledmessages.Store.
func (s *Store) ReleaseProposal(ctx context.Context, id uuid.UUID) error {
	return s.q(ctx).ReleaseProposal(ctx, id)
}

// LapsedProposals implements scheduledmessages.Store.
func (s *Store) LapsedProposals(ctx context.Context, limit int) ([]scheduledmessages.Proposal, error) {
	rows, err := s.q(ctx).LapsedProposals(ctx, limit32(limit))
	return toProposals(rows), err
}

// ProposalAccounts implements scheduledmessages.Store.
func (s *Store) ProposalAccounts(ctx context.Context) ([]uuid.UUID, error) {
	return s.q(ctx).ProposalAccounts(ctx)
}

// DropProposals implements scheduledmessages.Store.
func (s *Store) DropProposals(ctx context.Context, before time.Time, accounts []uuid.UUID) ([]scheduledmessages.Proposal, error) {
	rows, err := s.q(ctx).DropProposals(ctx, gen.DropProposalsParams{Before: before, Accounts: accounts})
	return toProposals(rows), err
}

// ProposalsOf implements scheduledmessages.Store.
func (s *Store) ProposalsOf(ctx context.Context, l module.Listing) ([]scheduledmessages.Proposal, error) {
	k := keyOf(l)
	rows, err := s.q(ctx).ProposalsOf(ctx, gen.ProposalsOfParams{
		OwnerID: l.UserID, Channels: l.Channels, Continues: k.continues, AfterAt: k.at, AfterID: k.id, RowLimit: limit32(l.Limit),
	})
	return toProposals(rows), err
}

// CountProposals implements scheduledmessages.Store.
func (s *Store) CountProposals(ctx context.Context, accountID uuid.UUID) (int, error) {
	n, err := s.q(ctx).CountProposals(ctx, accountID)
	return int(n), err
}

// ProposalsFor implements scheduledmessages.Store.
func (s *Store) ProposalsFor(ctx context.Context, ownerID uuid.UUID) ([]scheduledmessages.Proposal, error) {
	rows, err := s.q(ctx).AllProposalsFor(ctx, ownerID)
	return toProposals(rows), err
}

func toProposals(rows []gen.ScheduledmessagesProposal) []scheduledmessages.Proposal {
	out := make([]scheduledmessages.Proposal, len(rows))
	for i, r := range rows {
		out[i] = toProposal(r)
	}
	return out
}

func toProposal(r gen.ScheduledmessagesProposal) scheduledmessages.Proposal {
	return scheduledmessages.Proposal{
		ID: r.ID, UserID: r.UserID, OwnerID: r.OwnerID, KeyID: maybe.Value(r.KeyID), CreatedAt: r.CreatedAt.UTC(), Markdown: r.Markdown,
		ChannelID: r.ChannelID, ThreadRootID: maybe.Value(r.ThreadRootID),
		MessageID: maybe.Value(r.MessageID), ClaimedUntil: maybe.Value(r.ClaimedUntil).UTC(), Edited: r.Edited,
	}
}
