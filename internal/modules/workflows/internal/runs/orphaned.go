// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// A channel's workflow acts on its owner's access: when the owner's
// account is disabled or leaves the channel, it pauses and the channel's
// other owners hear of it, so nobody takes a workflow for working that
// starts nothing (docs/explanation/workflows.md, "Identity"). An admin who
// is no member keeps theirs, as admins manage every channel's workflows. A
// person's own workflow pauses with their account.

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
	owned, err := s.p.Store.OwnedBy(ctx, userID)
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
		page, err := s.p.Store.All(ctx, after, maxPerRound)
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
		if len(page) < maxPerRound {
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
	now := s.p.Now()
	orphaned, err := s.orphaned(ctx, w)
	if err != nil || !orphaned {
		return false, err
	}
	if err := s.p.Definitions.Pause(ctx, w, workflows.ErrorOwnerLost, now); err != nil {
		return false, err
	}
	s.leaveIdle(ctx, w, w.ChannelID)
	return true, nil
}

func (s *Service) orphaned(ctx context.Context, w workflows.Workflow) (bool, error) {
	owner, lost, err := s.actor(ctx, w, w.ChannelID)
	if err != nil || lost != "" || w.Personal() {
		return lost != "", err
	}
	// Whoever left a public channel still reads it, but owns nothing there.
	c, err := s.p.Chat.Channel(owner, w.ChannelID)
	if err != nil {
		return false, err // gone between the two reads: the next round sees it
	}
	p, err := identity.PrincipalFrom(owner)
	return c.Role == "" && p.Role != identity.RoleAdmin, err
}
