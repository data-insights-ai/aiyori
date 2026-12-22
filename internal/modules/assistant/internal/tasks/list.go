// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tasks

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// AssistantTasks lists, by id after the cursor, the caller's own
// follow-ups, recurring tasks and long jobs (assistantID zero), or every
// one of an assistant the caller manages: their own assistant's, or any
// assistant's for an admin. Another person's item is theirs: it shows
// what and where only while the caller reads its channel, and is
// withheld otherwise (withhold). A key limited to channels lists none
// (ErrForbidden): a task may read a channel outside them.
func (s *Service) AssistantTasks(ctx context.Context, assistantID, cursor uuid.UUID, limit int) (Page, error) {
	p, err := caller(ctx)
	if err != nil {
		return Page{}, err
	}
	if p.Limited() {
		return Page{}, fmt.Errorf("%w: a key limited to channels reaches no assistant's tasks", ErrForbidden)
	}
	if assistantID != (uuid.UUID{}) && !s.manages(ctx, p, assistantID) {
		return Page{}, ErrNotFound
	}
	limit = paging.Limit(limit)
	items, err := s.Store.AssistantTasksOf(ctx, p.UserID, assistantID, cursor, limit+1)
	if err != nil {
		return Page{}, err
	}
	page := pageOf(items, limit)
	reads := map[uuid.UUID]bool{}
	for i, t := range page.Items {
		if t.UserID == p.UserID {
			continue
		}
		read, known := reads[t.ChannelID]
		if !known {
			read = t.ChannelID != (uuid.UUID{}) && s.reads(ctx, t.ChannelID)
			reads[t.ChannelID] = read
		}
		if !read {
			page.Items[i] = withhold(t)
		}
	}
	return page, nil
}

// reads says the caller may read the channel now.
func (s *Service) reads(ctx context.Context, channelID uuid.UUID) bool {
	_, err := s.Chat.Channel(ctx, channelID)
	return err == nil
}

// withhold is another person's item as its assistant's manager sees it:
// what kind and when, never what it does, where, or what it reported.
func withhold(t AssistantTask) AssistantTask {
	t.Withheld = true
	t.Instruction, t.Status, t.Tool = "", "", ""
	t.ChannelID, t.ThreadRootID = uuid.UUID{}, uuid.UUID{}
	return t
}

// CancelAgentTask cancels one for the person it is for, or for whoever
// manages its assistant. A follow-up or a task is removed; a long job is
// marked canceled, and the work role cancels the MCP task and closes its
// answer.
func (s *Service) CancelAgentTask(ctx context.Context, id uuid.UUID) error {
	p, err := caller(ctx)
	if err != nil {
		return err
	}
	if p.Limited() {
		return fmt.Errorf("%w: a key limited to channels reaches no assistant's tasks", ErrForbidden)
	}
	// Identity is asked before the transaction (assistantOf).
	seen, owner, err := s.assistantOf(ctx, id)
	if err != nil {
		return err
	}
	manages := s.manages(ctx, p, seen.AssistantID)
	return s.inTx(ctx, func(ctx context.Context, tx Store, events *emitter) error {
		t, err := tx.AssistantTaskForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if t.UserID != p.UserID && !manages {
			return ErrNotFound
		}
		if t.Copied {
			return fmt.Errorf("%w: the upgrade to 0.5.0 made this task a workflow; change the workflow", ErrConflict)
		}
		taskEvents(events, t, owner)
		if t.Kind != KindConnector {
			return tx.DeleteAssistantTask(ctx, id)
		}
		t.Canceled = true
		return tx.UpdateAssistantTask(ctx, t)
	})
}

// manages says p may manage the assistant's tasks: its owner, or an admin.
func (s *Service) manages(ctx context.Context, p identity.Principal, assistantID uuid.UUID) bool {
	a, err := s.Accounts.AssistantAccount(ctx, assistantID)
	if err != nil {
		return false
	}
	return p.ActsAsAdmin() || a.OwnerID != nil && *a.OwnerID == p.UserID
}

// assistantOf reads the task id and the owner of its assistant before a
// transaction on it: a task keeps its assistant, so the answer stays
// right and the transaction short.
func (s *Service) assistantOf(ctx context.Context, id uuid.UUID) (AssistantTask, uuid.UUID, error) {
	t, err := s.Store.AssistantTask(ctx, id)
	if err != nil {
		return AssistantTask{}, uuid.UUID{}, err
	}
	return t, s.ownerOf(ctx, t.AssistantID), nil
}

// ownerOf is the person who owns an assistant, zero for the
// organization's or one that is gone.
func (s *Service) ownerOf(ctx context.Context, assistantID uuid.UUID) uuid.UUID {
	a, err := s.Accounts.AssistantAccount(ctx, assistantID)
	if err != nil || a.OwnerID == nil {
		return uuid.UUID{}
	}
	return *a.OwnerID
}

// LongJob returns a long job for the work role, which follows it; it
// checks no caller. ErrNotFound once it ended or its person was deleted.
func (s *Service) LongJob(ctx context.Context, id uuid.UUID) (AssistantTask, error) {
	t, err := s.Store.AssistantTask(ctx, id)
	if err == nil && t.Kind != KindConnector {
		return AssistantTask{}, ErrNotFound
	}
	return t, err
}

// LongJobProgress stores a long job's progress line; it checks no caller.
func (s *Service) LongJobProgress(ctx context.Context, id uuid.UUID, line string) error {
	_, owner, err := s.assistantOf(ctx, id)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(ctx context.Context, tx Store, events *emitter) error {
		t, err := tx.AssistantTask(ctx, id)
		if err != nil {
			return err
		}
		line = status(line)
		if t.Status == line {
			return nil
		}
		t.Status = line
		taskEvents(events, t, owner)
		return tx.SetAssistantTaskStatus(ctx, id, line)
	})
}

// EndLongJob removes a long job whose result is in, or that failed or was
// canceled; it checks no caller, and one already gone is no error.
func (s *Service) EndLongJob(ctx context.Context, id uuid.UUID) error {
	_, owner, err := s.assistantOf(ctx, id)
	if err == nil {
		err = s.inTx(ctx, func(ctx context.Context, tx Store, events *emitter) error {
			t, err := tx.AssistantTask(ctx, id)
			if err != nil {
				return err
			}
			taskEvents(events, t, owner)
			return tx.DeleteAssistantTask(ctx, id)
		})
	}
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// LongJobCursor is where a listing of long jobs goes on: after the job
// created at CreatedAt with ID; the zero value starts at the oldest.
type LongJobCursor struct {
	CreatedAt time.Time
	ID        uuid.UUID
}

// CursorOf is the cursor that goes on after t.
func CursorOf(t AssistantTask) LongJobCursor { return LongJobCursor{CreatedAt: t.CreatedAt, ID: t.ID} }

// LongJobsBefore lists, oldest first, up to limit long jobs created
// before a time after the cursor, for the work role to end those its
// queue lost; it checks no caller.
func (s *Service) LongJobsBefore(ctx context.Context, before time.Time, after LongJobCursor, limit int) ([]AssistantTask, error) {
	return s.Store.LongJobsBefore(ctx, before, after, limit)
}

// EraseOf deletes the tasks for a person with their account; compliance
// asks, through the module's personal part.
func (s *Service) EraseOf(ctx context.Context, userID uuid.UUID) error {
	return s.Store.EraseTasksOf(ctx, userID)
}
