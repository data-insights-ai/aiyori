// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// SendProposal posts a proposal as the service account that made it, with
// the owner's edit when edit is not nil. Only the account's owner sends
// it. The account is rebuilt as it is now, with the key it proposed with:
// one that may no longer post there is a conflict, and the proposal stays
// for the owner to discard.
//
// The post and the proposal's deletion are two transactions, so a send
// claims the proposal first (claimProposal) with the id its message is
// posted with, and deletes it only once chat has the message. A send that
// failed midway (a crash, a timeout) leaves the claim; once it lapsed, by
// the database's clock, no attempt under it can still commit. Then a
// later send, or the round (SettleProposals), asks chat for that id: a
// message posted is the send's, else the next post takes a new id, so
// the message sorts and counts as unread by when it was posted.
func (s *Service) SendProposal(ctx context.Context, id uuid.UUID, edit *string) (chat.MessageView, error) {
	p, err := Poster(ctx)
	if err != nil {
		return chat.MessageView{}, err
	}
	m, err := s.store.Proposal(ctx, p.UserID, id)
	if err == nil {
		err = Reach(p, m.ChannelID)
	}
	if err != nil {
		return chat.MessageView{}, err
	}
	if m.OwnerID != p.UserID {
		return chat.MessageView{}, fmt.Errorf("%w: only the account's owner sends its proposal", ErrForbidden)
	}
	if err := s.mayDecide(ctx, m); err != nil {
		return chat.MessageView{}, err
	}
	// The edit goes into the post only: a proposal kept after a refused
	// post is still the account's own text.
	text := m.Markdown
	if edit != nil {
		if text, err = chat.NormalizeMarkdown(*edit); err != nil {
			return chat.MessageView{}, err
		}
	}
	account, err := s.proposer(ctx, m)
	if err != nil {
		return chat.MessageView{}, err
	}
	// The attempt (the claim, a retry's questions to chat, the post) ends
	// within half the lease from before the claim, whose lease starts
	// later, so nothing under the claim commits after it lapsed and the
	// round may decide on its id. The app's clock checks it too before the
	// post, as a stall need not show in the context.
	deadline := s.now().Add(s.lease / 2)
	attempt, cancel := context.WithTimeout(account, s.lease/2)
	defer cancel()
	claimed, err := s.claimProposal(attempt, m, text != m.Markdown)
	if err != nil {
		return chat.MessageView{}, err
	}
	if !s.now().Before(deadline) {
		// The claim lapses unsettled; a later send or the round decides.
		return chat.MessageView{}, fmt.Errorf("sending the proposal took too long; send it again in a minute: %w", context.DeadlineExceeded)
	}
	sent, err := s.chat.Post(attempt, m.ChannelID, chat.NewMessage{ID: claimed.MessageID, ThreadRootID: m.ThreadRootID, Markdown: text})
	_, passing := postFailure(err)
	switch {
	case err == nil:
		// A retry's post answers the message an earlier send posted, with
		// that send's text: claimed.Edited is that send's. The round may
		// have settled and audited it meanwhile.
		deleted, err := s.settleProposal(ctx, claimed, true)
		if deleted {
			s.recordSent(ctx, p, claimed, sent.ID)
		}
		return sent, err
	case passing != nil:
		// Whether chat took it is unknown: the claim stays, and once it
		// lapsed its id tells a later send or the round.
		return chat.MessageView{}, passing
	}
	// Refused before anything was posted under the id (chat answers a
	// posted one first), and no other attempt holds it: the next send
	// takes a new id.
	_, settleErr := s.settleProposal(ctx, claimed, false)
	return chat.MessageView{}, errors.Join(refused(err), settleErr)
}

// claimProposal holds m for one send for the lease, with the id its
// message is posted with and whether its text is the owner's edit. When
// an earlier send's claim lapsed unsettled, it asks chat whether that
// send posted: if so, the claim keeps its id, which chat answers with
// that message; if not, no attempt can post it any more, and it takes a
// new id. A send that holds it already is a conflict, so of two sends at
// once one posts.
func (s *Service) claimProposal(ctx context.Context, m Proposal, edited bool) (Proposal, error) {
	claimed, retry, err := s.store.ClaimProposal(ctx, m.OwnerID, m.ID, s.lease, uuid.NewV7(), edited)
	if errors.Is(err, ErrNotFound) {
		return Proposal{}, fmt.Errorf("%w: the proposal is being sent", ErrConflict)
	}
	if err != nil || !retry {
		return claimed, err
	}
	posted, err := s.chat.PostedBy(ctx, m.UserID, m.ChannelID, claimed.MessageID)
	switch {
	case errors.Is(err, chat.ErrIDTaken):
	case err != nil:
		return Proposal{}, err
	case posted:
		return claimed, nil
	}
	fresh := uuid.NewV7()
	if err := s.store.RenewProposalID(ctx, m.ID, claimed.MessageID, fresh, edited); err != nil {
		return Proposal{}, err
	}
	claimed.MessageID, claimed.Edited = fresh, edited
	return claimed, nil
}

// settleProposal stores how the send that claimed m ended: sent, chat
// has its message and the proposal goes; else nothing was posted, and it
// waits again for a send with a new id. It leaves a proposal that changed
// since (discarded, claimed again, or settled by another). deleted is
// whether this call deleted it: only that one audits the send.
func (s *Service) settleProposal(ctx context.Context, m Proposal, sent bool) (deleted bool, err error) {
	err = s.InTx(ctx, func(ctx context.Context, tx Store, events *Emitter) error {
		current, err := tx.ProposalForUpdate(ctx, m.OwnerID, m.ID)
		// A send that claimed it since settles it itself, unless chat has
		// the message.
		if errors.Is(err, ErrNotFound) || err == nil && (current.MessageID != m.MessageID ||
			!sent && !current.ClaimedUntil.Equal(m.ClaimedUntil)) {
			return nil
		}
		if err != nil {
			return err
		}
		if !sent {
			return tx.ReleaseProposal(ctx, current.ID)
		}
		events.Add(proposalEvent(current))
		if err := tx.DeleteProposal(ctx, current.ID); err != nil {
			return err
		}
		deleted = true
		return nil
	})
	return deleted && err == nil, err
}

// recordSent audits the send of m as messageID by p, its owner (with no
// key for the round), with whether the text posted was their edit.
func (s *Service) recordSent(ctx context.Context, p identity.Principal, m Proposal, messageID uuid.UUID) {
	s.audit.Record(ctx, audit.Entry{
		Action: audit.MessageProposalSent, Target: "messages/" + messageID.String(), Actor: p.UserID, KeyID: p.KeyID, Outcome: audit.OutcomeSuccess,
		Details: map[string]string{"account": m.UserID.String(), "proposal": m.ID.String(), "edited": strconv.FormatBool(m.Edited)},
	})
}

// SettleProposals settles up to a batch of proposals whose send ended
// without settling them (a crash, a timeout) and whose claim lapsed by
// the database's clock, and returns how many: one chat has the message
// of is deleted and its send audited, any other waits again for a send
// with a new id. Each api instance runs it in its round.
func (s *Service) SettleProposals(ctx context.Context) (int, error) {
	lapsed, err := s.store.LapsedProposals(ctx, s.batch)
	if err != nil {
		return 0, err
	}
	var errs []error
	for _, m := range lapsed {
		posted, err := s.chat.PostedBy(ctx, m.UserID, m.ChannelID, m.MessageID)
		if err != nil && !errors.Is(err, chat.ErrIDTaken) {
			errs = append(errs, fmt.Errorf("proposal %s: %w", m.ID, err))
			continue
		}
		deleted, err := s.settleProposal(ctx, m, posted)
		if err != nil {
			errs = append(errs, fmt.Errorf("proposal %s: %w", m.ID, err))
			continue
		}
		// An owner's send that found it posted meanwhile audited it.
		if deleted {
			s.recordSent(ctx, identity.Principal{UserID: m.OwnerID}, m, m.MessageID)
		}
	}
	return len(lapsed), errors.Join(errs...)
}

// mayDecide refuses the owner, the caller, sending m when they could no
// longer have their account propose it: the owner's text goes out as the
// account, so the owner must still use the account as issuing it a key
// would allow (no guest, the workspace still lets them create one) and
// still read the conversation it goes to.
func (s *Service) mayDecide(ctx context.Context, m Proposal) error {
	switch err := s.accounts.MayUseOwn(ctx, m.UserID); {
	case errors.Is(err, identity.ErrForbidden), errors.Is(err, identity.ErrConflict), errors.Is(err, identity.ErrNotFound):
		return fmt.Errorf("%w: you may no longer act through this service account", ErrForbidden)
	case err != nil:
		return err
	}
	if err := s.chat.CanRead(ctx, m.ChannelID); err != nil {
		if errors.Is(err, chat.ErrNotFound) {
			return fmt.Errorf("%w: you no longer read the conversation it goes to", ErrForbidden)
		}
		return err
	}
	return nil
}

// proposer is the proposal's account as it would post now: with what its
// key may do, and still owned by the person who decides.
func (s *Service) proposer(ctx context.Context, m Proposal) (context.Context, error) {
	account, failure, err := s.authorOf(ctx, m.UserID, m.KeyID)
	if err != nil {
		return nil, err
	}
	if failure != "" {
		return nil, fmt.Errorf("%w: the account can no longer post (%s)", ErrConflict, failure)
	}
	actx := identity.WithPrincipal(ctx, account)
	u, err := s.accounts.Me(actx)
	if err != nil {
		return nil, err
	}
	if u.OwnerID == nil || *u.OwnerID != m.OwnerID {
		return nil, fmt.Errorf("%w: the account has another owner now", ErrConflict)
	}
	return actx, nil
}

// refused is a post chat refused as a conflict with its reason; any other
// error passes.
func refused(err error) error {
	failure, passing := postFailure(err)
	if passing != nil || failure == "" {
		return passing
	}
	return fmt.Errorf("%w: the account can no longer post there (%s): %w", ErrConflict, failure, err)
}
