// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package billing

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Policy returns the billing policy to everyone signed in, so people
// know which key pays what they ask.
func (s *Service) Policy(ctx context.Context) (Policy, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return "", err
	}
	return s.store.Policy(ctx)
}

// SetPolicy changes the billing policy; admins only.
func (s *Service) SetPolicy(ctx context.Context, p Policy) (Policy, error) {
	caller, err := admin(ctx)
	if err != nil {
		return "", err
	}
	if !p.Valid() {
		return "", invalid("policy", "organization, channel_and_user or mixed")
	}
	ch, err := s.changed(ctx)
	if err != nil {
		return "", err
	}
	if err := s.store.SetPolicy(ctx, p, caller.UserID, s.now(), ch); err != nil {
		return "", err
	}
	s.note(ctx, audit.AIBillingUpdated, "ai-billing", map[string]string{"policy": string(p)})
	s.lift(ctx, runs.ScopeOrganization, uuid.UUID{}, uuid.UUID{})
	return p, nil
}

// PersonLimit is a person's own monthly limit on each organization key,
// set by an admin in place of the keys' default.
type PersonLimit struct {
	UserID       uuid.UUID
	MonthlyLimit Micros
	UpdatedBy    uuid.UUID
	UpdatedAt    time.Time
}

// PersonLimits lists the people's own limits; admins only.
func (s *Service) PersonLimits(ctx context.Context) ([]PersonLimit, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	return s.store.PersonLimits(ctx)
}

// SetPersonLimit gives a person their own monthly limit; admins only.
func (s *Service) SetPersonLimit(ctx context.Context, userID uuid.UUID, limit Micros) (PersonLimit, error) {
	caller, err := admin(ctx)
	if err != nil {
		return PersonLimit{}, err
	}
	l := PersonLimit{UserID: userID, MonthlyLimit: limit, UpdatedBy: caller.UserID, UpdatedAt: s.now()}
	ch, err := s.changed(ctx)
	if err != nil {
		return PersonLimit{}, err
	}
	if err := s.store.SetPersonLimit(ctx, l, ch); err != nil {
		return PersonLimit{}, err
	}
	s.note(ctx, audit.AIPersonLimitSet, "users/"+userID.String(), map[string]string{"monthlyLimitUsd": limit.Text()})
	s.lift(ctx, runs.ScopeOrganization, uuid.UUID{}, userID)
	return l, nil
}

// DeletePersonLimit lets the keys' default hold for a person again.
func (s *Service) DeletePersonLimit(ctx context.Context, userID uuid.UUID) error {
	if _, err := admin(ctx); err != nil {
		return err
	}
	ch, err := s.changed(ctx)
	if err != nil {
		return err
	}
	if err := s.store.DeletePersonLimit(ctx, userID, ch); err != nil {
		return err
	}
	s.note(ctx, audit.AIPersonLimitRemoved, "users/"+userID.String(), nil)
	s.lift(ctx, runs.ScopeOrganization, uuid.UUID{}, userID)
	return nil
}

// Grouping is what usage is summed by.
type Grouping string

// The groupings of usage.
const (
	ByPerson  Grouping = "person"
	ByChannel Grouping = "channel"
	ByModel   Grouping = "model"
)

// UsageQuery asks for the runs of a span summed by a grouping, only
// those one person asked for when PersonID is not nil.
type UsageQuery struct {
	From, To time.Time
	By       Grouping
	PersonID *uuid.UUID
}

// UsageRow is the sum of one group: a person's or channel's id, or a
// provider and model.
type UsageRow struct {
	Group        string
	Provider     string
	Runs         int
	InputTokens  int64
	OutputTokens int64
	Cost         Micros
}

// ThisMonth is when the service's clock is, in UTC: the month usage
// shows unless one is named.
func (s *Service) ThisMonth() time.Time { return s.now().UTC() }

// Usage sums the runs of the month that holds month: an admin's of
// everyone, anyone else's of their own.
func (s *Service) Usage(ctx context.Context, month time.Time, by Grouping) ([]UsageRow, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	if by != ByPerson && by != ByChannel && by != ByModel {
		return nil, invalid("by", "person, channel or model")
	}
	q := UsageQuery{By: by}
	q.From, q.To = monthOf(month)
	if !p.ActsAsAdmin() {
		q.PersonID = &p.UserID
	}
	return s.store.Usage(ctx, q)
}

func admin(ctx context.Context) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, err
	}
	if !p.ActsAsAdmin() {
		return identity.Principal{}, assistant.ErrForbidden
	}
	return p, nil
}
