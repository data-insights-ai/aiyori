// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tasks

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// RunDue wakes the due follow-ups and tasks, a batch at a time, until
// none is left or ctx ends; it returns how many it handled. The api's
// round calls it every Interval.
func (s *Service) RunDue(ctx context.Context) (int, error) {
	var total int
	for ctx.Err() == nil {
		n, err := s.wakeAssistants(ctx)
		total += n
		if err != nil || n < s.Batch {
			return total, err
		}
	}
	return total, nil
}

// wakeAssistants claims and wakes up to a batch of due follow-ups and
// recurring tasks, one at a time, as messages are sent: a claim with the
// id the answer opens with and a lease, the wake through chat, then the
// outcome. Chat opens an answer once per id (WakeAssistant), so a retry
// after a crash wakes the assistant once.
func (s *Service) wakeAssistants(ctx context.Context) (int, error) {
	var errs []error
	n := 0
	for ; n < s.Batch && ctx.Err() == nil; n++ {
		t, err := s.Store.ClaimAssistantTask(ctx, s.Lease, uuid.NewV7())
		if errors.Is(err, ErrNotFound) {
			break
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("claim an assistant's task: %w", err))
			break
		}
		if err := s.wake(ctx, t); err != nil {
			errs = append(errs, fmt.Errorf("wake assistant task %s: %w", t.ID, err))
		}
	}
	return n, errors.Join(errs...)
}

// wake opens t's answer within half the lease and settles t: a follow-up
// is done, a recurring task waits for its next run. A place that is gone
// ends a follow-up and skips a task's run; any other error is passing,
// and the claim's lease retries it.
func (s *Service) wake(ctx context.Context, t AssistantTask) error {
	attempt, cancel := context.WithTimeout(ctx, s.Lease/2)
	err := s.openWake(attempt, t)
	cancel()
	if err != nil {
		return err
	}
	// A task keeps its assistant: its owner is asked before the transaction.
	owner := s.ownerOf(ctx, t.AssistantID)
	return s.inTx(ctx, func(ctx context.Context, tx Store, events *emitter) error {
		current, err := tx.AssistantTaskForUpdate(ctx, t.ID)
		if errors.Is(err, ErrNotFound) || err == nil && current.AttemptID != t.AttemptID {
			return nil // canceled meanwhile, or settled by another instance
		}
		if err != nil {
			return err
		}
		taskEvents(events, current, owner)
		if current.Kind != KindRecurring {
			return tx.DeleteAssistantTask(ctx, t.ID)
		}
		current.RunAt = nextRun(current.RunAt, current.Repeat, current.TimeZone, s.Now())
		current.AttemptID, current.ClaimedUntil = uuid.UUID{}, time.Time{}
		return tx.UpdateAssistantTask(ctx, current)
	})
}

// openWake asks chat to open the answer of t: a follow-up in its thread,
// a task in its owner's direct conversation with the assistant, opened
// as the owner, with the key they set it with (ADR 0009). Nil when the
// place is gone, the owner may no longer sign in or that key is revoked
// or may not do it: there is nothing to open, and the assistant does not
// run.
func (s *Service) openWake(ctx context.Context, t AssistantTask) error {
	confirmedBy := t.ConfirmedBy
	if t.PersonSet {
		confirmedBy = t.UserID
	}
	req := wake.Request{
		ReplyID: t.AttemptID, AssistantID: t.AssistantID, For: t.UserID, KeyID: t.KeyID, ChannelID: t.ChannelID, ThreadRootID: t.ThreadRootID,
		Asked: t.Asked, Wake: wakes.Wake{Kind: wakes.WakeFollowUp, ItemID: t.ID, Instruction: t.Instruction, Depth: t.Depth, AgentDepth: t.AgentDepth,
			ConfirmedBy: confirmedBy,
		},
	}
	owner, err := s.Accounts.PrincipalOf(ctx, t.UserID, t.KeyID)
	if err == nil && t.Kind == KindRecurring {
		owner, err = owner.Doing(identity.ScopeChatWrite)
	}
	if errors.Is(err, identity.ErrNotFound) || errors.Is(err, identity.ErrUnauthenticated) || errors.Is(err, identity.ErrForbidden) {
		return nil
	}
	if err != nil {
		return err
	}
	// The owner's key bounds what an assistant that is no member reads.
	req.Person = owner
	if t.Kind == KindRecurring {
		dm, err := s.Chat.OpenDirect(identity.WithPrincipal(ctx, owner), []uuid.UUID{t.AssistantID})
		if err != nil {
			return gone(err)
		}
		req.ChannelID, req.ThreadRootID, req.Asked = dm.ID, uuid.UUID{}, chat.AskedByDirect
		req.Wake.Kind, req.Wake.ScopeID = wakes.WakeTask, t.ChannelID
	}
	return gone(s.Chat.WakeAssistant(ctx, req))
}

// gone is nil for chat's refusals, which a later attempt meets again: the
// place is gone, archived or closed to the person.
func gone(err error) error {
	for _, refusal := range []error{chat.ErrNotFound, chat.ErrArchived, chat.ErrForbidden, chat.ErrInvalidInput, chat.ErrConflict, identity.ErrNotFound} {
		if errors.Is(err, refusal) {
			return nil
		}
	}
	return err
}

// nextRun is a recurring task's first run after now: the same time of
// day in its time zone, the next day, weekday or week after prev.
func nextRun(prev time.Time, r Repeat, zone string, now time.Time) time.Time {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	local := prev.In(loc)
	step := 1
	if r == RepeatWeekly {
		step = 7
	}
	for i := step; ; i += step {
		c := time.Date(local.Year(), local.Month(), local.Day()+i, local.Hour(), local.Minute(), local.Second(), 0, loc)
		if r == RepeatWeekdays && (c.Weekday() == time.Saturday || c.Weekday() == time.Sunday) {
			continue
		}
		if c.After(now) {
			return c
		}
	}
}
