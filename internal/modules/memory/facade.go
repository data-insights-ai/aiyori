// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memory

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Record is the channels' record, which internal/record keeps; the wire
// hands it to the facade (Use), which the assistant module calls.
type Record interface {
	Propose(ctx context.Context, in Proposal) ([]Entry, error)
	Remembered(ctx context.Context, channelID uuid.UUID) ([]Entry, error)
	Close(ctx context.Context, in Closing) ([]Entry, error)
}

// Use makes the facade answer the record's calls with r.
func (s *Service) Use(r Record) { s.record = r }

// Propose stores entries proposed from a conversation (Record).
func (s *Service) Propose(ctx context.Context, in Proposal) ([]Entry, error) {
	return s.record.Propose(ctx, in)
}

// Remembered is what a channel keeps confirmed and open for a run
// (Record).
func (s *Service) Remembered(ctx context.Context, channelID uuid.UUID) ([]Entry, error) {
	return s.record.Remembered(ctx, channelID)
}

// Close closes answered questions and done action items as an assistant
// (Record).
func (s *Service) Close(ctx context.Context, in Closing) ([]Entry, error) {
	return s.record.Close(ctx, in)
}

// Decided is what a person made of the proposal id of a workflow's run:
// accepted once confirmed, rejected once rejected or its message deleted
// (Rejection), else open, also when it went without anyone's decision
// (retention, an erasure). It checks no caller: the workflows module asks
// it of the proposal its own step made, whose id it fixed; an entry or a
// rejection of another run is ErrConflict, as proposing its id is.
func (s *Service) Decided(ctx context.Context, id, workflowRunID uuid.UUID) (Decision, error) {
	e, err := s.p.Store.Entry(ctx, id)
	switch {
	case errors.Is(err, ErrNotFound):
		return s.rejected(ctx, id, workflowRunID)
	case err != nil:
		return DecisionOpen, err
	case e.By.Kind != ByWorkflow || e.By.RunID != workflowRunID:
		return DecisionOpen, fmt.Errorf("%w: the entry is not the run's", ErrConflict)
	case e.State == StateConfirmed:
		return DecisionAccepted, nil
	}
	return DecisionOpen, nil
}

// rejected is the decision on a proposal that is gone: rejected when a
// person rejected it, open when nobody decided.
func (s *Service) rejected(ctx context.Context, id, workflowRunID uuid.UUID) (Decision, error) {
	r, err := s.p.Store.Rejection(ctx, id)
	switch {
	case errors.Is(err, ErrNotFound):
		return DecisionOpen, nil
	case err != nil:
		return DecisionOpen, err
	case r.WorkflowRunID != workflowRunID:
		return DecisionOpen, fmt.Errorf("%w: the rejection is not the run's", ErrConflict)
	}
	return DecisionRejected, nil
}

// Entry is one entry for a caller who reads its channel; ErrNotFound for
// anyone else, as for an entry that is gone. The workflows module reads
// the entry of a channel-entries.changed it heard as the workflow's owner.
func (s *Service) Entry(ctx context.Context, id uuid.UUID) (Entry, error) {
	e, err := s.p.Store.Entry(ctx, id)
	if err != nil {
		return Entry{}, err
	}
	_, err = s.p.Chat.Channel(ctx, e.ChannelID)
	switch {
	case chat.Unreadable(err):
		return Entry{}, ErrNotFound
	case err != nil:
		return Entry{}, err
	}
	return e, nil
}

// FollowUpsDue lists up to limit of a channel's confirmed, open entries
// of kind that name a person, whose time came in [from, to), by id after
// the cursor: a question's confirmation, an action item's due date. It
// checks no caller: the event rules remind each such person of their own entries alone
// (internal/modules/assistant/internal/rules), and the workflows module's
// recordChanged trigger starts a run per entry that is overdue, for an
// owner it checked reads the channel.
func (s *Service) FollowUpsDue(ctx context.Context, channelID uuid.UUID, kind Kind, from, to time.Time, after uuid.UUID, limit int) ([]Entry, error) {
	if kind != KindQuestion && kind != KindActionItem {
		return nil, fmt.Errorf("%w: kind: question or actionItem", ErrInvalidInput)
	}
	return s.p.Store.FollowUpsDue(ctx, channelID, kind, from, to, after, limit)
}

// NotesFor are the notes an assistant's run reads for its owner: none
// unless ownerID owns the assistant now. It checks no caller; the work
// role's runs ask it for a run of the owner's own (a direct conversation,
// a task, a command).
func (s *Service) NotesFor(ctx context.Context, assistantID, ownerID uuid.UUID) ([]Note, error) {
	a, err := s.p.Accounts.AssistantAccount(ctx, assistantID)
	switch {
	case errors.Is(err, identity.ErrNotFound):
		return nil, nil
	case err != nil:
		return nil, err
	case a.OwnerID == nil || *a.OwnerID != ownerID:
		return nil, nil // not the person's assistant: none of their notes
	}
	return s.p.Store.NotesOf(ctx, ownerID, assistantID)
}

// DropReminder removes e's reminder, best effort: one left over is the
// owner's to mark done, and the item itself is right.
func (s *Service) DropReminder(ctx context.Context, e Entry) {
	if e.ReminderID != (uuid.UUID{}) {
		_ = s.p.Reminders.DropReminder(context.WithoutCancel(ctx), e.OwnerID, e.ReminderID)
	}
}
