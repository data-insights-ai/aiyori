// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessagestest

import (
	"cmp"
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
)

// InsertProposal implements scheduledmessages.Store.
func (s *Store) InsertProposal(_ context.Context, m scheduledmessages.Proposal) error {
	defer s.lock()()
	s.data().proposals[m.ID] = m
	return nil
}

// Proposal implements scheduledmessages.Store.
func (s *Store) Proposal(_ context.Context, userID, id uuid.UUID) (scheduledmessages.Proposal, error) {
	defer s.lock()()
	m, ok := s.data().proposals[id]
	if !ok || m.OwnerID != userID && m.UserID != userID {
		return scheduledmessages.Proposal{}, scheduledmessages.ErrNotFound
	}
	return m, nil
}

// ProposalForUpdate implements scheduledmessages.Store.
func (s *Store) ProposalForUpdate(ctx context.Context, userID, id uuid.UUID) (scheduledmessages.Proposal, error) {
	return s.Proposal(ctx, userID, id)
}

// DeleteProposal implements scheduledmessages.Store.
func (s *Store) DeleteProposal(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	delete(s.data().proposals, id)
	return nil
}

// ProposalsOf implements scheduledmessages.Store: the owner's.
func (s *Store) ProposalsOf(_ context.Context, l module.Listing) ([]scheduledmessages.Proposal, error) {
	defer s.lock()()
	return moduletest.Keyed(s.data().proposals, l, false, func(m scheduledmessages.Proposal) (moduletest.Item, time.Time) {
		return moduletest.Item{ID: m.ID, User: m.OwnerID, Channel: m.ChannelID}, m.CreatedAt
	}), nil
}

// CountProposals implements scheduledmessages.Store.
func (s *Store) CountProposals(_ context.Context, accountID uuid.UUID) (int, error) {
	defer s.lock()()
	return moduletest.Count(s.data().proposals, func(m scheduledmessages.Proposal) bool { return m.UserID == accountID }), nil
}

// ProposalsFor implements scheduledmessages.Store.
func (s *Store) ProposalsFor(_ context.Context, ownerID uuid.UUID) ([]scheduledmessages.Proposal, error) {
	defer s.lock()()
	var out []scheduledmessages.Proposal
	for _, m := range s.data().proposals {
		if m.OwnerID == ownerID {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(a, b scheduledmessages.Proposal) int { return a.ID.Compare(b.ID) })
	return out, nil
}

// ClaimProposal implements scheduledmessages.Store, by the store's clock.
func (s *Store) ClaimProposal(
	_ context.Context, ownerID, id uuid.UUID, lease time.Duration, newID uuid.UUID, edited bool,
) (scheduledmessages.Proposal, bool, error) {
	defer s.lock()()
	now := s.now()
	m, ok := s.data().proposals[id]
	if !ok || m.OwnerID != ownerID || m.ClaimedUntil.After(now) {
		return scheduledmessages.Proposal{}, false, scheduledmessages.ErrNotFound
	}
	retry := m.MessageID != (uuid.UUID{})
	if !retry {
		m.MessageID, m.Edited = newID, edited
	}
	m.ClaimedUntil = now.Add(lease)
	s.data().proposals[id] = m
	return m, retry, nil
}

// RenewProposalID implements scheduledmessages.Store.
func (s *Store) RenewProposalID(_ context.Context, id, oldID, newID uuid.UUID, edited bool) error {
	defer s.lock()()
	if m, ok := s.data().proposals[id]; ok && m.MessageID == oldID {
		m.MessageID, m.Edited = newID, edited
		s.data().proposals[id] = m
	}
	return nil
}

// ReleaseProposal implements scheduledmessages.Store.
func (s *Store) ReleaseProposal(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	if m, ok := s.data().proposals[id]; ok {
		m.MessageID, m.ClaimedUntil, m.Edited = uuid.UUID{}, time.Time{}, false
		s.data().proposals[id] = m
	}
	return nil
}

// LapsedProposals implements scheduledmessages.Store, by the store's clock.
func (s *Store) LapsedProposals(_ context.Context, limit int) ([]scheduledmessages.Proposal, error) {
	defer s.lock()()
	now := s.now()
	var out []scheduledmessages.Proposal
	for _, m := range s.data().proposals {
		if !m.ClaimedUntil.IsZero() && !m.ClaimedUntil.After(now) {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(a, b scheduledmessages.Proposal) int {
		return cmp.Or(a.ClaimedUntil.Compare(b.ClaimedUntil), a.ID.Compare(b.ID))
	})
	return out[:min(len(out), limit)], nil
}

// ProposalAccounts implements scheduledmessages.Store.
func (s *Store) ProposalAccounts(_ context.Context) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for _, m := range s.data().proposals {
		if !slices.Contains(out, m.UserID) {
			out = append(out, m.UserID)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out, nil
}

// DropProposals implements scheduledmessages.Store.
func (s *Store) DropProposals(_ context.Context, before time.Time, accounts []uuid.UUID) ([]scheduledmessages.Proposal, error) {
	defer s.lock()()
	var out []scheduledmessages.Proposal
	for id, m := range s.data().proposals {
		if m.CreatedAt.Before(before) || slices.Contains(accounts, m.UserID) {
			out = append(out, m)
			delete(s.data().proposals, id)
		}
	}
	return out, nil
}
