// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// reminded reports whether the entry keeps its owner reminded: an open
// action item in effect (confirmed, or by automation where the channel
// acts) with an owner and a due date; only a confirmed one must have both.
func reminded(e memory.Entry) bool {
	return e.Kind == memory.KindActionItem && e.InEffect() && !e.Closed() && e.OwnerID != (uuid.UUID{}) && !e.DueAt.IsZero()
}

func validKind(k memory.Kind) bool {
	return k == memory.KindDecision || k == memory.KindQuestion || k == memory.KindActionItem
}

// Propose stores entries from a conversation of a channel the caller
// reads, each linked to a message there: proposals, which count once a
// person confirms them. An assistant's run proposes as the assistant, or
// as the person a command reads for (Proposal.Assistant); a person or an
// outside agent with a key proposes as themselves.
func (s *Service) Propose(ctx context.Context, in memory.Proposal) ([]memory.Entry, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	if len(in.Entries) == 0 || len(in.Entries) > memory.MaxPerProposal {
		return nil, fmt.Errorf("%w: entries: 1 to %d", memory.ErrInvalidInput, memory.MaxPerProposal)
	}
	if err := s.recordable(ctx, in.ChannelID); err != nil {
		return nil, err
	}
	if err := s.notHeld(ctx, in.RunID); err != nil {
		return nil, err
	}
	entries, err := s.newEntries(ctx, p, in)
	if err != nil {
		return nil, err
	}
	set, err := s.remindAll(ctx, entries)
	if err != nil {
		return nil, err
	}
	inserted, err := s.insert(ctx, p.UserID, in, entries, nil)
	// A reminder set for an entry that was not stored goes; one stored
	// before under the same id (proposedBefore) keeps its own.
	for i, e := range set {
		if err != nil || !slices.Contains(inserted, i) {
			s.DropReminder(ctx, e)
		}
	}
	return entries, err
}

// stillCheck says, in an insert's transaction, whether its entries are
// still to be stored (a poll that was not deleted meanwhile).
type stillCheck func(context.Context) (bool, error)

// insert is insertOnce, tried once more when another proposal of a fixed
// id overlapped (a poll's two deliveries, two jobs of one workflow run)
// and committed first: the second transaction finds its entry
// (proposedBefore). A full record stays full, so it is not tried again.
func (s *Service) insert(ctx context.Context, actor uuid.UUID, in memory.Proposal, entries []memory.Entry, still stillCheck) ([]int, error) {
	inserted, err := s.insertOnce(ctx, actor, in, entries, still)
	if errors.Is(err, memory.ErrConflict) && !errors.Is(err, ErrFull) {
		return s.insertOnce(ctx, actor, in, entries, still)
	}
	return inserted, err
}

// insertOnce stores the entries not proposed before, within the channel's
// bounds, and tells the owner of each action item in effect, in one
// transaction; it returns the indexes it stored. still, when set, is
// asked in that transaction whether to store anything at all.
func (s *Service) insertOnce(ctx context.Context, actor uuid.UUID, in memory.Proposal, entries []memory.Entry, still stillCheck) ([]int, error) {
	var inserted []int
	err := s.InTx(ctx, func(ctx context.Context, tx memory.Store, events *memory.Emitter) error {
		if still != nil {
			if ok, err := still(ctx); err != nil || !ok {
				return err
			}
		}
		fresh, err := proposedBefore(ctx, tx, in, entries)
		if err != nil {
			return err
		}
		all, proposed, err := tx.CountEntries(ctx, in.ChannelID)
		switch {
		case err != nil:
			return err
		case proposed+len(fresh) > memory.MaxProposed:
			return full{fmt.Errorf("%w: a channel holds at most %d proposals; confirm or reject some first", memory.ErrConflict, memory.MaxProposed)}
		case all+len(fresh) > memory.MaxEntries:
			return full{fmt.Errorf("%w: a channel keeps at most %d entries", memory.ErrConflict, memory.MaxEntries)}
		}
		for _, i := range fresh {
			if err := tx.InsertEntry(ctx, entries[i]); err != nil {
				return err
			}
			if err := tellOwner(ctx, tx, actor, memory.Entry{}, entries[i]); err != nil {
				return err
			}
			events.Add(memory.EntryEvent(entries[i], memory.ChangeWritten))
		}
		inserted = fresh
		return nil
	})
	return inserted, err
}

// remindAll sets the owner's reminder of each action item in effect
// (reminded) before the entries are stored, as change does for a
// confirmed one, and returns those it set by index; a failure drops them.
func (s *Service) remindAll(ctx context.Context, entries []memory.Entry) (map[int]memory.Entry, error) {
	set := map[int]memory.Entry{}
	for i, e := range entries {
		if !reminded(e) || !e.DueAt.After(s.Now()) {
			continue
		}
		withReminder, err := s.remind(ctx, e)
		if err != nil {
			for _, e := range set {
				s.DropReminder(ctx, e)
			}
			return nil, err
		}
		entries[i], set[i] = withReminder, withReminder
	}
	return set, nil
}

// newEntries are in's entries, checked, by their proposer, each in effect
// or a proposal (decide).
func (s *Service) newEntries(ctx context.Context, p identity.Principal, in memory.Proposal) ([]memory.Entry, error) {
	proposer, requested, err := s.proposer(ctx, p, in)
	if err != nil {
		return nil, err
	}
	by, err := s.byOf(ctx, proposer, in)
	if err != nil {
		return nil, err
	}
	now := s.Now()
	entries := make([]memory.Entry, len(in.Entries))
	for i, n := range in.Entries {
		e := memory.Entry{
			ID: cmp.Or(n.ID, uuid.NewV7()), ChannelID: in.ChannelID, Kind: n.Kind, State: memory.StateProposed, MessageID: n.MessageID,
			OwnerID: n.OwnerID, DueAt: n.DueAt, ProposedBy: proposer, RequestedBy: requested, By: by, CreatedAt: now, UpdatedAt: now,
		}
		if e.Text, e.MessageAt, err = s.checked(ctx, e, n.Text); err != nil {
			return nil, fmt.Errorf("entries[%d]: %w", i, err)
		}
		entries[i] = e
	}
	return entries, s.decide(ctx, in, by, entries)
}

// proposedBefore puts in entries' place those of a fixed id that exist
// already, as proposed before, marks those a person rejected before
// (Entry.Rejected), and returns the indexes of the others. An entry or a
// rejection of that id in another channel is a conflict.
func proposedBefore(ctx context.Context, tx memory.Store, in memory.Proposal, entries []memory.Entry) ([]int, error) {
	var fresh []int
	for i, n := range in.Entries {
		if n.ID == (uuid.UUID{}) {
			fresh = append(fresh, i)
			continue
		}
		old, err := tx.Entry(ctx, n.ID)
		switch {
		case errors.Is(err, memory.ErrNotFound):
			rejected, err := rejectedBefore(ctx, tx, in, n.ID)
			if err != nil {
				return nil, fmt.Errorf("entries[%d]: %w", i, err)
			}
			if !rejected {
				fresh = append(fresh, i)
			}
			// A rejected proposal counts nowhere.
			entries[i].Rejected = rejected
			entries[i].Acting = entries[i].Acting && !rejected
		case err != nil:
			return nil, err
		case old.ChannelID != in.ChannelID:
			return nil, fmt.Errorf("%w: entries[%d]: the id is taken", memory.ErrConflict, i)
		default:
			entries[i] = old
		}
	}
	return fresh, nil
}

// rejectedBefore reports whether a person rejected the proposal of id
// before, which a workflow's run that proposes it again must not bring
// back (docs/explanation/workflows.md, "Once").
func rejectedBefore(ctx context.Context, tx memory.Store, in memory.Proposal, id uuid.UUID) (bool, error) {
	r, err := tx.Rejection(ctx, id)
	switch {
	case errors.Is(err, memory.ErrNotFound):
		return false, nil
	case err != nil:
		return false, err
	case r.ChannelID != in.ChannelID || r.WorkflowRunID != in.WorkflowRunID:
		// Only the run that proposed it proposes the id again.
		return false, fmt.Errorf("%w: the id is taken", memory.ErrConflict)
	}
	return true, nil
}

// proposer is who proposes and for whom: the caller, or the assistant
// that reads as the caller, for them.
func (s *Service) proposer(ctx context.Context, p identity.Principal, in memory.Proposal) (by, requested uuid.UUID, err error) {
	if in.Assistant == (uuid.UUID{}) {
		return p.UserID, in.For, nil
	}
	a, err := s.Accounts.AssistantAccount(ctx, in.Assistant)
	if err != nil || a.Disabled {
		return uuid.UUID{}, uuid.UUID{}, fmt.Errorf("%w: assistant: an enabled assistant", memory.ErrInvalidInput)
	}
	return a.ID, cmp.Or(in.For, p.UserID), nil
}

// recordable checks that the caller reads a channel whose text the
// server reads: an end-to-end encrypted one keeps no record (ADR 0006).
func (s *Service) recordable(ctx context.Context, channelID uuid.UUID) error {
	c, err := s.Chat.Channel(ctx, channelID)
	if err != nil {
		return err
	}
	if c.Encrypted {
		return chat.ErrEncrypted
	}
	return nil
}

// notHeld refuses a proposal of a run whose answer is held for the person
// who asked (chat's Answer.HeldFor): it read their own data, and the
// channel reads the record.
func (s *Service) notHeld(ctx context.Context, runID uuid.UUID) error {
	if runID == (uuid.UUID{}) {
		return nil
	}
	m, err := s.Chat.Message(ctx, runID)
	if err != nil {
		return err
	}
	if m.Answer.HeldFor != (uuid.UUID{}) {
		return fmt.Errorf("%w: the answer is held for the person who asked, who sees it first; propose nothing from it", memory.ErrConflict)
	}
	return nil
}

// checked returns a new entry's text normalized and checks the entry as
// the caller: its kind, its message in its channel, and what its kind
// holds (assigned). It returns the text and when the message was written,
// which the entry follows into retention.
func (s *Service) checked(ctx context.Context, e memory.Entry, raw string) (string, time.Time, error) {
	if !validKind(e.Kind) {
		return "", time.Time{}, fmt.Errorf("%w: kind: decision, question or actionItem", memory.ErrInvalidInput)
	}
	m, err := s.Chat.Message(ctx, e.MessageID)
	if err != nil || m.ChannelID != e.ChannelID || m.Deleted() {
		return "", time.Time{}, fmt.Errorf("%w: messageId: a message of this channel", memory.ErrInvalidInput)
	}
	text, err := s.assigned(ctx, e, raw)
	return text, m.CreatedAt, err
}

// assigned returns e's text normalized and checks what its kind holds:
// an owner, a person, who does an action item or whom a question is
// asked (never a decision's), and an action item's due date when set.
func (s *Service) assigned(ctx context.Context, e memory.Entry, raw string) (string, error) {
	text, err := entryText(raw)
	if err != nil {
		return "", err
	}
	if e.Kind != memory.KindActionItem && !e.DueAt.IsZero() {
		return "", fmt.Errorf("%w: dueAt: an action item's only", memory.ErrInvalidInput)
	}
	if e.Kind == memory.KindDecision && e.OwnerID != (uuid.UUID{}) {
		return "", fmt.Errorf("%w: ownerId: a question's or an action item's only", memory.ErrInvalidInput)
	}
	if e.OwnerID != (uuid.UUID{}) {
		kinds, err := s.Accounts.Kinds(ctx, []uuid.UUID{e.OwnerID})
		if err != nil {
			return "", err
		}
		if kinds[e.OwnerID] != identity.KindPerson {
			return "", fmt.Errorf("%w: ownerId: a person", memory.ErrInvalidInput)
		}
	}
	if !e.DueAt.IsZero() {
		if err := s.due(e.DueAt); err != nil {
			return "", err
		}
	}
	return text, nil
}

// due checks an action item's due date: after now, within MaxAhead.
func (s *Service) due(at time.Time) error {
	now := s.Now()
	if !at.After(now) || at.After(now.Add(memory.MaxAhead)) {
		return fmt.Errorf("%w: dueAt: a time after now and within a year", memory.ErrInvalidInput)
	}
	return nil
}

func entryText(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	if text == "" || utf8.RuneCountInString(text) > maxText || !utf8.ValidString(text) {
		return "", fmt.Errorf("%w: text: 1 to %d characters", memory.ErrInvalidInput, maxText)
	}
	return text, nil
}

// Entries lists a channel's entries the caller reads, by id after the
// cursor, those of f only.
func (s *Service) Entries(ctx context.Context, channelID uuid.UUID, f memory.Filter, cursor uuid.UUID, limit int) (memory.Page[memory.Entry], error) {
	if f.Kind != "" && !validKind(f.Kind) {
		return memory.Page[memory.Entry]{}, fmt.Errorf("%w: kind: decision, question or actionItem", memory.ErrInvalidInput)
	}
	if f.State != "" && f.State != memory.StateProposed && f.State != memory.StateConfirmed {
		return memory.Page[memory.Entry]{}, fmt.Errorf("%w: state: proposed or confirmed", memory.ErrInvalidInput)
	}
	if _, err := s.Chat.Channel(ctx, channelID); err != nil {
		return memory.Page[memory.Entry]{}, err
	}
	limit = paging.Limit(limit)
	items, err := s.Store.EntriesOf(ctx, channelID, f, cursor, limit+1)
	if err != nil {
		return memory.Page[memory.Entry]{}, err
	}
	if len(items) <= limit {
		return memory.Page[memory.Entry]{Items: items}, nil
	}
	items = items[:limit]
	return memory.Page[memory.Entry]{Items: items, Next: items[len(items)-1].ID}, nil
}
