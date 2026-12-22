// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package orphans pauses the workflows whose owner may no longer act for
// them.
package orphans

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// A channel's workflow acts on its owner's access: when the owner's
// account is disabled or leaves the channel, it pauses and the channel's
// other owners hear of it, so nobody takes a workflow for working that
// starts nothing (docs/explanation/workflows.md, "Identity"). An admin who
// is no member keeps theirs, as admins manage every channel's workflows. A
// person's own workflow pauses with their account.

// Runs is what the module's runs know of a workflow's place.
type Runs interface {
	// Actor is a context that acts for w in channelID now, or the code of
	// why nothing may act there.
	Actor(ctx context.Context, w workflows.Workflow, channelID uuid.UUID) (context.Context, string, error)
	// LeaveIdle takes w's account out of place once no run there is open.
	LeaveIdle(ctx context.Context, w workflows.Workflow, place uuid.UUID)
}

// Definitions pauses a workflow.
type Definitions interface {
	// Pause disables a workflow without a caller, for a cause from at.
	Pause(ctx context.Context, w workflows.Workflow, reason string, at time.Time) error
}

// Store reads the workflows.
type Store interface {
	// OwnedBy are the workflows a person owns.
	OwnedBy(ctx context.Context, userID uuid.UUID) ([]workflows.Workflow, error)
	// All returns up to limit of the workspace's workflows with an id
	// above after, by id.
	All(ctx context.Context, after uuid.UUID, limit int) ([]workflows.Workflow, error)
}

// Chat reads a channel as its caller.
type Chat interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
}

// Service pauses what lost its owner.
type Service struct {
	Store       Store
	Definitions Definitions
	Runs        Runs
	Chat        Chat
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// pageSize is how many workflows PauseOrphaned reads at a time.
const pageSize = 100

// OwnerDisabled pauses the workflows of a disabled account
// (identity's account.disabled, without a caller).
func (s *Service) OwnerDisabled(ctx context.Context, userID uuid.UUID) error {
	return s.pauseOwned(ctx, userID, func(workflows.Workflow) bool { return true })
}

// OwnerLeft pauses the workflows of a channel whose owner left it or was
// removed (chat's member.removed, without a caller).
func (s *Service) OwnerLeft(ctx context.Context, channelID, userID uuid.UUID) error {
	return s.pauseOwned(ctx, userID, func(w workflows.Workflow) bool { return w.ChannelID == channelID })
}

func (s *Service) pauseOwned(ctx context.Context, userID uuid.UUID, of func(workflows.Workflow) bool) error {
	if userID == (uuid.UUID{}) {
		return nil
	}
	owned, err := s.Store.OwnedBy(ctx, userID)
	if err != nil {
		return err
	}
	var errs []error
	for _, w := range owned {
		if of(w) {
			_, err := s.pauseOrphaned(ctx, w)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// PauseOrphaned pauses every workflow whose owner lost what it
// acts on, and says how many: what the events above missed, an owner who
// left before 0.5.1 or a job discarded after its retries.
func (s *Service) PauseOrphaned(ctx context.Context) (int, error) {
	paused := 0
	var errs []error
	var after uuid.UUID
	for {
		page, err := s.Store.All(ctx, after, pageSize)
		if err != nil {
			return paused, errors.Join(append(errs, err)...)
		}
		for _, w := range page {
			// One that fails is tried again next round; the others go on.
			ok, err := s.pauseOrphaned(ctx, w)
			if err != nil {
				errs = append(errs, fmt.Errorf("workflow %s: %w", w.ID, err))
			}
			if ok {
				paused++
			}
		}
		if len(page) < pageSize {
			return paused, errors.Join(errs...)
		}
		after = page[len(page)-1].ID
	}
}

// pauseOrphaned pauses w if its owner may no longer act for it, in a
// channel's workflow in its channel, which its account leaves once
// its open runs ended.
func (s *Service) pauseOrphaned(ctx context.Context, w workflows.Workflow) (bool, error) {
	if !w.Enabled || w.Workspace() {
		return false, nil
	}
	now := s.now()
	orphaned, err := s.orphaned(ctx, w)
	if err != nil || !orphaned {
		return false, err
	}
	if err := s.Definitions.Pause(ctx, w, workflows.ErrorOwnerLost, now); err != nil {
		return false, err
	}
	s.Runs.LeaveIdle(ctx, w, w.ChannelID)
	return true, nil
}

func (s *Service) orphaned(ctx context.Context, w workflows.Workflow) (bool, error) {
	owner, lost, err := s.Runs.Actor(ctx, w, w.ChannelID)
	if err != nil || lost != "" || w.Personal() {
		return lost != "", err
	}
	// Whoever left a public channel still reads it, but owns nothing there.
	c, err := s.Chat.Channel(owner, w.ChannelID)
	if err != nil {
		return false, err // gone between the two reads: the next round sees it
	}
	p, err := identity.PrincipalFrom(owner)
	return c.Role == "" && p.Role != identity.RoleAdmin, err
}

func (s *Service) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}
