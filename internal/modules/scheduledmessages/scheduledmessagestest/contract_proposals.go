// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessagestest

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
)

func newProposal(account, owner, channel uuid.UUID) scheduledmessages.Proposal {
	return scheduledmessages.Proposal{
		ID: uuid.NewV7(), UserID: account, OwnerID: owner, KeyID: uuid.NewV7(), Markdown: "draft",
		ChannelID: channel, CreatedAt: time.Now().UTC().Truncate(time.Microsecond),
	}
}

func proposals(t *testing.T, s scheduledmessages.Store) {
	ctx := t.Context()
	owner, account, channel := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	m := newProposal(account, owner, channel)
	m.ThreadRootID = uuid.NewV7()
	other := newProposal(uuid.NewV7(), uuid.NewV7(), channel)
	for _, p := range []scheduledmessages.Proposal{m, other} {
		if err := s.InsertProposal(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	for _, reader := range []uuid.UUID{owner, account} {
		got, err := s.Proposal(ctx, reader, m.ID)
		if err != nil || got != m {
			t.Errorf("read by %v: %+v, %v", reader, got, err)
		}
	}
	if _, err := s.Proposal(ctx, other.OwnerID, m.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("another person's: %v", err)
	}
	listed, err := s.ProposalsOf(ctx, module.Listing{UserID: owner, Limit: 10})
	if err != nil || len(listed) != 1 || listed[0].ID != m.ID {
		t.Errorf("the owner's list: %+v, %v", listed, err)
	}
	if listed, _ := s.ProposalsOf(ctx, module.Listing{UserID: account, Limit: 10}); len(listed) != 0 {
		t.Errorf("the account lists: %+v", listed)
	}
	if listed, _ := s.ProposalsOf(ctx, module.Listing{UserID: owner, Channels: []uuid.UUID{uuid.NewV7()}, Limit: 10}); len(listed) != 0 {
		t.Errorf("a key limited to another channel: %+v", listed)
	}
	proposalClaims(t, s, m)
	proposalsDropped(t, s)
	proposalsErased(t, s, m, other)
}

// proposalClaims: a claim holds the proposal by the store's clock, keeps
// its id and edit for a retry once it lapsed, takes a renewed id, and is
// released.
func proposalClaims(t *testing.T, s scheduledmessages.Store, m scheduledmessages.Proposal) {
	ctx := t.Context()
	first := uuid.NewV7()
	got, retry, err := s.ClaimProposal(ctx, m.OwnerID, m.ID, time.Hour, first, true)
	if err != nil || retry || got.MessageID != first || !got.Edited || got.ClaimedUntil.IsZero() {
		t.Fatalf("first claim: %+v %v %v", got, retry, err)
	}
	if _, _, err := s.ClaimProposal(ctx, m.OwnerID, m.ID, time.Hour, uuid.NewV7(), false); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("claimed while held: %v", err)
	}
	if lapsed, err := s.LapsedProposals(ctx, 10); err != nil || len(lapsed) != 0 {
		t.Errorf("lapsed while held: %+v, %v", lapsed, err)
	}
	if err := s.ReleaseProposal(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	proposalRetries(t, s, m)
}

// proposalRetries: a claim that lapsed is listed, a retry keeps its id
// and edit, a renewed id replaces them, and the release clears all.
func proposalRetries(t *testing.T, s scheduledmessages.Store, m scheduledmessages.Proposal) {
	ctx := t.Context()
	// A negative lease has lapsed at once, by either clock.
	second := uuid.NewV7()
	got, retry, err := s.ClaimProposal(ctx, m.OwnerID, m.ID, -time.Second, second, false)
	if err != nil || retry || got.MessageID != second {
		t.Fatalf("claim after the release: %+v %v %v", got, retry, err)
	}
	lapsed, err := s.LapsedProposals(ctx, 10)
	if err != nil || len(lapsed) != 1 || lapsed[0].ID != m.ID || lapsed[0].MessageID != second {
		t.Errorf("lapsed: %+v, %v", lapsed, err)
	}
	if got, retry, err = s.ClaimProposal(ctx, m.OwnerID, m.ID, -time.Second, uuid.NewV7(), true); err != nil || !retry || got.MessageID != second || got.Edited {
		t.Errorf("retry: %+v %v %v", got, retry, err)
	}
	proposalRenewed(t, s, m, second)
}

// proposalRenewed: a renewed id replaces the claimed one and its edit,
// and the release clears all.
func proposalRenewed(t *testing.T, s scheduledmessages.Store, m scheduledmessages.Proposal, second uuid.UUID) {
	ctx := t.Context()
	third := uuid.NewV7()
	if err := s.RenewProposalID(ctx, m.ID, second, third, true); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Proposal(ctx, m.OwnerID, m.ID); err != nil || got.MessageID != third || !got.Edited {
		t.Errorf("renewed: %+v, %v", got, err)
	}
	if err := s.ReleaseProposal(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Proposal(ctx, m.OwnerID, m.ID); err != nil || got != m {
		t.Errorf("released: %+v, %v", got, err)
	}
}

// proposalsErased: m and other are stored; the export and count see m,
// and the erasure of an account or an owner deletes theirs.
func proposalsErased(t *testing.T, s scheduledmessages.Store, m, other scheduledmessages.Proposal) {
	ctx := t.Context()
	owner, account := m.OwnerID, m.UserID
	if n, err := s.CountProposals(ctx, account); err != nil || n != 1 {
		t.Errorf("count: %d, %v", n, err)
	}
	if all, err := s.ProposalsFor(ctx, owner); err != nil || len(all) != 1 {
		t.Errorf("export: %+v, %v", all, err)
	}
	if err := s.ErasePerson(ctx, account); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Proposal(ctx, owner, m.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("after the account's erasure: %v", err)
	}
	if err := s.ErasePerson(ctx, other.OwnerID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Proposal(ctx, other.UserID, other.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("after the owner's erasure: %v", err)
	}
	if err := s.DeleteProposal(ctx, uuid.NewV7()); err != nil {
		t.Errorf("deleting none: %v", err)
	}
}

// proposalsDropped: the old ones and those of the named accounts go, the
// rest stays.
func proposalsDropped(t *testing.T, s scheduledmessages.Store) {
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Microsecond)
	old, fresh, disabled := newProposal(uuid.NewV7(), uuid.NewV7(), uuid.NewV7()), newProposal(uuid.NewV7(), uuid.NewV7(), uuid.NewV7()),
		newProposal(uuid.NewV7(), uuid.NewV7(), uuid.NewV7())
	old.CreatedAt = now.Add(-time.Hour)
	for _, m := range []scheduledmessages.Proposal{old, fresh, disabled} {
		if err := s.InsertProposal(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	accounts, err := s.ProposalAccounts(ctx)
	if err != nil || !slices.Contains(accounts, old.UserID) || !slices.Contains(accounts, disabled.UserID) {
		t.Errorf("accounts: %v, %v", accounts, err)
	}
	dropped, err := s.DropProposals(ctx, now.Add(-time.Minute), []uuid.UUID{disabled.UserID})
	if err != nil || len(dropped) != 2 {
		t.Errorf("dropped: %+v, %v", dropped, err)
	}
	if _, err := s.Proposal(ctx, fresh.OwnerID, fresh.ID); err != nil {
		t.Errorf("the fresh one: %v", err)
	}
	if err := s.DeleteProposal(ctx, fresh.ID); err != nil {
		t.Fatal(err)
	}
}
