// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compliance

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

// Policy returns the workspace's policy for everyone signed in, as the
// privacy notice tells them; Fixed gives the periods the server sets.
func (s *Service) Policy(ctx context.Context) (Policy, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return Policy{}, err
	}
	return s.deps.Store.Policy(ctx)
}

// Fixed returns the periods the server's configuration sets.
func (s *Service) Fixed() Fixed { return s.fixed }

// SetPolicy replaces the workspace's policy; only a caller acting as
// admin may. Channels with a shorter period keep theirs; the others
// follow the new one.
func (s *Service) SetPolicy(ctx context.Context, p Policy) (Policy, error) {
	caller, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Policy{}, err
	}
	if !caller.ActsAsAdmin() {
		return Policy{}, identity.ErrForbidden
	}
	if err := p.check(); err != nil {
		return Policy{}, err
	}
	if err := s.deps.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.SavePolicy(ctx, p, s.now()); err != nil {
			return err
		}
		return tx.Emit(ctx, retentionUpdated())
	}); err != nil {
		return Policy{}, err
	}
	s.record(ctx, audit.RetentionUpdated, "retention", map[string]string{
		"messageDays": strconv.Itoa(p.MessageDays), "notificationReadDays": strconv.Itoa(p.NotificationReadDays),
		"notificationDays": strconv.Itoa(p.NotificationDays),
	})
	return p, nil
}

// ChannelRetention returns a channel's retention to those who read it.
func (s *Service) ChannelRetention(ctx context.Context, channelID uuid.UUID) (ChannelRetention, error) {
	if _, err := s.deps.Chats.Channel(ctx, channelID); err != nil {
		return ChannelRetention{}, err
	}
	return s.channelRetention(ctx, channelID)
}

func (s *Service) channelRetention(ctx context.Context, channelID uuid.UUID) (ChannelRetention, error) {
	workspace, err := s.deps.Store.Policy(ctx)
	if err != nil {
		return ChannelRetention{}, err
	}
	own, err := s.deps.Store.ChannelPolicy(ctx, channelID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return ChannelRetention{}, err
	}
	return ChannelRetention{ChannelID: channelID, MessageDays: own.MessageDays, EffectiveDays: shorter(own.MessageDays, workspace.MessageDays)}, nil
}

// SetChannelRetention gives a channel a period of its own, at most the
// workspace's, or lets it follow the workspace again (0). Its owners and
// admins may; a direct conversation follows the workspace.
func (s *Service) SetChannelRetention(ctx context.Context, channelID uuid.UUID, days int) (ChannelRetention, error) {
	caller, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return ChannelRetention{}, err
	}
	c, err := s.deps.Chats.Channel(ctx, channelID)
	if err != nil {
		return ChannelRetention{}, err
	}
	if c.Kind == chat.KindDirect {
		return ChannelRetention{}, fmt.Errorf("%w: channelId: a direct conversation follows the workspace's retention", ErrInvalidInput)
	}
	if c.Role != chat.RoleOwner && !caller.ActsAsAdminIn(channelID) {
		return ChannelRetention{}, identity.ErrForbidden
	}
	workspace, err := s.deps.Store.Policy(ctx)
	if err != nil {
		return ChannelRetention{}, err
	}
	if days < 0 || days > MaxMessageDays || (workspace.MessageDays > 0 && days > workspace.MessageDays) {
		return ChannelRetention{}, fmt.Errorf("%w: messageDays: 0 to follow the workspace, or 1 to the workspace's %d", ErrInvalidInput, workspace.MessageDays)
	}
	if err := s.deps.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.SaveChannelPolicy(ctx, ChannelPolicy{ChannelID: channelID, MessageDays: days}, s.now()); err != nil {
			return err
		}
		return tx.Emit(ctx, channelRetentionUpdated(channelID))
	}); err != nil {
		return ChannelRetention{}, err
	}
	s.record(ctx, audit.ChannelRetentionUpdated, channelTarget(channelID), map[string]string{"messageDays": strconv.Itoa(days)})
	return s.channelRetention(ctx, channelID)
}
