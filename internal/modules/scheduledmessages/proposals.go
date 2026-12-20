// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// MaxProposals is how many proposals one service account may have waiting
// at once: a tool that proposes in a loop fills its owner's view no
// further.
const MaxProposals = 20

// ProposalMaxAge is how long a proposal waits for its owner: the round
// drops one older, as its text and the conversation have moved on.
const ProposalMaxAge = 7 * 24 * time.Hour

// Proposal is a message a person's service account (their AI tool)
// proposes. Nothing is posted until its owner sends it, as the account;
// only the owner sees it besides the account.
type Proposal struct {
	ID uuid.UUID
	// UserID is the service account that proposed it and posts it.
	UserID uuid.UUID
	// OwnerID is the account's owner when it proposed, who alone decides.
	OwnerID uuid.UUID
	// KeyID is the account's key it was proposed with; it is posted with
	// what that key may do when it is sent.
	KeyID uuid.UUID
	Place
	Markdown  string
	CreatedAt time.Time
	// MessageID is the id a send posts it with, kept from the send that
	// claimed it until it is settled, so a send after one that failed
	// midway asks chat for it first; the zero UUID before. Edited is
	// whether that send's text was the owner's edit. ClaimedUntil is when
	// a send's hold on it ends; zero when none holds it.
	MessageID    uuid.UUID
	Edited       bool
	ClaimedUntil time.Time
}

// NewProposal is what a message is proposed with.
type NewProposal struct {
	Place
	Markdown string
}

// Propose keeps a message the caller, a person's own service account,
// proposes for its owner to send, edit or discard, in a place it may post
// to now.
func (s *Service) Propose(ctx context.Context, in NewProposal) (Proposal, error) {
	p, err := Poster(ctx)
	if err != nil {
		return Proposal{}, err
	}
	me, err := s.accounts.Me(ctx)
	if err != nil {
		return Proposal{}, err
	}
	if me.Kind != identity.KindService || me.OwnerID == nil {
		return Proposal{}, fmt.Errorf("%w: only a person's own service account proposes messages", ErrForbidden)
	}
	text, err := chat.NormalizeMarkdown(in.Markdown)
	if err != nil {
		return Proposal{}, err
	}
	if err := s.chat.CanPost(ctx, in.ChannelID, chat.NewMessage{ThreadRootID: in.ThreadRootID, Markdown: text}); err != nil {
		return Proposal{}, err
	}
	m := Proposal{ID: uuid.NewV7(), UserID: p.UserID, OwnerID: *me.OwnerID, KeyID: p.KeyID, Place: in.Place, Markdown: text, CreatedAt: s.now()}
	err = s.InTx(ctx, func(ctx context.Context, tx Store, events *Emitter) error {
		n, err := tx.CountProposals(ctx, p.UserID)
		if err != nil {
			return err
		}
		if n >= MaxProposals {
			return fmt.Errorf("%w: at most %d proposals wait at once", ErrConflict, MaxProposals)
		}
		events.Add(proposalEvent(m))
		return tx.InsertProposal(ctx, m)
	})
	if err != nil {
		return Proposal{}, err
	}
	return m, nil
}

// MessageProposal returns a proposal the caller decides on, or one the
// caller proposed.
func (s *Service) MessageProposal(ctx context.Context, id uuid.UUID) (Proposal, error) {
	p, err := Caller(ctx)
	if err != nil {
		return Proposal{}, err
	}
	m, err := s.store.Proposal(ctx, p.UserID, id)
	if err == nil {
		err = Reach(p, m.ChannelID)
	}
	return m, err
}

// Waiting lists up to limit proposals that wait for the caller's
// decision, oldest first, behind after when it is not nil, in channelID
// when it is not zero (notify's listProposals). A key without
// schedule:read lists none.
func (s *Service) Waiting(ctx context.Context, channelID uuid.UUID, after *module.Key, limit int) ([]Proposal, error) {
	p, err := Caller(ctx)
	if err != nil || !p.Allows(identity.ScopeScheduleRead) {
		return nil, err
	}
	l := module.Listing{UserID: p.UserID, Channels: p.Channels, After: after, Limit: limit}
	if channelID != (uuid.UUID{}) {
		if !p.Reaches(channelID) {
			return nil, nil
		}
		l.Channels = []uuid.UUID{channelID}
	}
	return s.store.ProposalsOf(ctx, l)
}

// Decides returns a proposal the caller, its account's owner, decides;
// ErrNotFound for any other, and for a key without schedule:read.
func (s *Service) Decides(ctx context.Context, id uuid.UUID) (Proposal, error) {
	p, err := Caller(ctx)
	if err != nil {
		return Proposal{}, err
	}
	if !p.Allows(identity.ScopeScheduleRead) {
		return Proposal{}, ErrNotFound
	}
	m, err := s.MessageProposal(ctx, id)
	if err == nil && m.OwnerID != p.UserID {
		err = ErrNotFound
	}
	return m, err
}

// Accept sends a proposal the caller decides, with their edit if any
// (SendProposal); a key needs schedule:write as well.
func (s *Service) Accept(ctx context.Context, id uuid.UUID, edit *string) (chat.MessageView, error) {
	if err := deciding(ctx); err != nil {
		return chat.MessageView{}, err
	}
	return s.SendProposal(ctx, id, edit)
}

// Reject discards a proposal the caller decides; a key needs
// schedule:write as well.
func (s *Service) Reject(ctx context.Context, id uuid.UUID) error {
	if err := deciding(ctx); err != nil {
		return err
	}
	if _, err := s.Decides(ctx, id); err != nil {
		return err
	}
	return s.DiscardProposal(ctx, id)
}

// deciding refuses a key without schedule:write, the scope the owner's
// decisions on their accounts' messages always needed.
func deciding(ctx context.Context) error {
	p, err := Caller(ctx)
	if err == nil {
		_, err = p.Doing(identity.ScopeScheduleWrite)
	}
	return err
}

// DiscardProposal drops a proposal: its owner rejects it, or the account
// takes it back. Nothing is posted.
func (s *Service) DiscardProposal(ctx context.Context, id uuid.UUID) error {
	p, err := Caller(ctx)
	if err != nil {
		return err
	}
	return s.InTx(ctx, func(ctx context.Context, tx Store, events *Emitter) error {
		m, err := tx.ProposalForUpdate(ctx, p.UserID, id)
		if err != nil {
			return err
		}
		if err := Reach(p, m.ChannelID); err != nil {
			return err
		}
		events.Add(proposalEvent(m))
		return tx.DeleteProposal(ctx, id)
	})
}

func proposalEvent(m Proposal) Event {
	return Event{Type: ProposalChanged, UserID: m.OwnerID, ChannelID: m.ChannelID, MessageProposalID: m.ID}
}

// DropStaleProposals deletes the proposals older than ProposalMaxAge and
// those of disabled accounts, and returns how many; each owner hears of
// theirs. The round runs it.
func (s *Service) DropStaleProposals(ctx context.Context) (int, error) {
	waiting, err := s.store.ProposalAccounts(ctx)
	if err != nil {
		return 0, err
	}
	var disabled []uuid.UUID
	for _, id := range waiting {
		_, err := s.accounts.PrincipalOf(ctx, id, uuid.UUID{})
		switch {
		case errors.Is(err, identity.ErrNotFound):
			disabled = append(disabled, id)
		case err != nil:
			return 0, fmt.Errorf("look up account %s: %w", id, err)
		}
	}
	var dropped []Proposal
	err = s.InTx(ctx, func(ctx context.Context, tx Store, events *Emitter) error {
		var err error
		if dropped, err = tx.DropProposals(ctx, s.now().Add(-ProposalMaxAge), disabled); err != nil {
			return err
		}
		for _, m := range dropped {
			events.Add(proposalEvent(m))
		}
		return nil
	})
	return len(dropped), err
}
