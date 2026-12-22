// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"cmp"
	"context"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/postgres/gen"
)

// Workspace implements invocations.Store.
func (s *Store) Workspace(ctx context.Context) (bool, error) {
	return s.q(ctx).MentionWithoutMembership(ctx)
}

// SetWorkspace implements invocations.Store.
func (s *Store) SetWorkspace(ctx context.Context, on bool, at time.Time) error {
	return s.q(ctx).SetWorkspace(ctx, gen.SetWorkspaceParams{On: on, At: at})
}

// SwitchedOff implements invocations.Store.
func (s *Store) SwitchedOff(ctx context.Context, channel uuid.UUID) (bool, error) {
	return s.q(ctx).SwitchedOff(ctx, channel)
}

// TurnOff implements invocations.Store.
func (s *Store) TurnOff(ctx context.Context, sw invocations.Switch) error {
	return s.q(ctx).TurnOff(ctx, gen.TurnOffParams{ChannelID: sw.ChannelID, OffBy: sw.OffBy, OffAt: sw.OffAt})
}

// TurnOn implements invocations.Store.
func (s *Store) TurnOn(ctx context.Context, channel uuid.UUID) (bool, error) {
	n, err := s.q(ctx).TurnOn(ctx, channel)
	return n > 0, err
}

// PutPolicy implements invocations.Store.
func (s *Store) PutPolicy(ctx context.Context, p invocations.Policy) error {
	return s.q(ctx).PutPolicy(ctx, gen.PutPolicyParams{
		ChannelID: p.ChannelID, AgentID: p.AgentID, GrantReach: string(p.Grant.Reach), GrantDocuments: p.Grant.Documents,
		SetBy: p.SetBy, SetAt: p.SetAt,
	})
}

// RemovePolicy implements invocations.Store.
func (s *Store) RemovePolicy(ctx context.Context, channel, agent uuid.UUID) (bool, error) {
	n, err := s.q(ctx).RemovePolicy(ctx, gen.RemovePolicyParams{Channel: channel, Agent: agent})
	return n > 0, err
}

// PoliciesIn implements invocations.Store.
func (s *Store) PoliciesIn(ctx context.Context, channel uuid.UUID) ([]invocations.Policy, error) {
	rows, err := s.q(ctx).PoliciesIn(ctx, channel)
	return all(rows, policy), err
}

func policy(r gen.InvocationsPolicy) invocations.Policy {
	return invocations.Policy{
		ChannelID: r.ChannelID, AgentID: r.AgentID, SetBy: r.SetBy, SetAt: r.SetAt,
		Grant: invocations.Grant{Reach: invocations.Reach(r.GrantReach), Documents: r.GrantDocuments},
	}
}

// GiveYes implements invocations.Store.
func (s *Store) GiveYes(ctx context.Context, c invocations.Consent) error {
	return s.q(ctx).GiveYes(ctx, gen.GiveYesParams{ChannelID: c.ChannelID, AgentID: c.AgentID, MemberID: c.MemberID, SaidAt: c.SaidAt})
}

// Withdraw implements invocations.Store.
func (s *Store) Withdraw(ctx context.Context, channel, agent, member uuid.UUID) (bool, error) {
	n, err := s.q(ctx).Withdraw(ctx, gen.WithdrawParams{Channel: channel, Agent: agent, Member: member})
	return n > 0, err
}

// ConsentsIn implements invocations.Store.
func (s *Store) ConsentsIn(ctx context.Context, channel uuid.UUID) ([]invocations.Consent, error) {
	rows, err := s.q(ctx).ConsentsIn(ctx, channel)
	return all(rows, consent), err
}

func consent(r gen.InvocationsConsent) invocations.Consent {
	return invocations.Consent{ChannelID: r.ChannelID, AgentID: r.AgentID, MemberID: r.MemberID, SaidAt: r.SaidAt, ErasedAt: timeOf(r.ErasedAt)}
}

// NoticeOf implements invocations.Store.
func (s *Store) NoticeOf(ctx context.Context, person, agent uuid.UUID) (invocations.Notice, bool, error) {
	rows, err := s.q(ctx).NoticeOf(ctx, gen.NoticeOfParams{Person: person, Agent: agent})
	if err != nil || len(rows) == 0 {
		return invocations.Notice{}, false, err
	}
	r := rows[0]
	return invocations.Notice{PersonID: r.PersonID, AgentID: r.AgentID, Host: r.Host, ShownAt: r.ShownAt}, true, nil
}

// PutNotice implements invocations.Store.
func (s *Store) PutNotice(ctx context.Context, n invocations.Notice) error {
	return s.q(ctx).PutNotice(ctx, gen.PutNoticeParams{PersonID: n.PersonID, AgentID: n.AgentID, Host: n.Host, ShownAt: n.ShownAt})
}

// PutOptIn implements invocations.Store.
func (s *Store) PutOptIn(ctx context.Context, e invocations.Envelope) error {
	return s.q(ctx).PutOptIn(ctx, gen.PutOptInParams{
		AgentID: e.AgentID, Version: safecast.IntToInt32(e.Version), Askers: askers(e), OptedInBy: e.OptedInBy, OptedInAt: e.OptedInAt,
	})
}

// askers is the choice e stores: without one, the column's default, as
// the release before writes it.
func askers(e invocations.Envelope) string {
	return string(cmp.Or(e.Askers, invocations.AskersKept))
}

func envelope(r gen.InvocationsEnvelope) invocations.Envelope {
	return invocations.Envelope{
		AgentID: r.AgentID, Version: int(r.Version), Askers: invocations.Askers(r.Askers), OptedInBy: r.OptedInBy, OptedInAt: r.OptedInAt,
	}
}

// OptOut implements invocations.Store.
func (s *Store) OptOut(ctx context.Context, agent uuid.UUID) (bool, error) {
	n, err := s.q(ctx).OptOut(ctx, agent)
	return n > 0, err
}

// Log implements invocations.Store.
func (s *Store) Log(ctx context.Context, f invocations.LogFilter, after uuid.UUID, limit int) ([]invocations.Invocation, error) {
	rows, err := s.q(ctx).Log(ctx, gen.LogParams{
		ByAgents: f.Agents != nil, Agents: ids(f.Agents), Channel: nullID(f.Channel), After: nullID(after),
		Max: safecast.IntToInt32(limit),
	})
	return all(rows, invocation), err
}

// Busiest implements invocations.Store.
func (s *Store) Busiest(ctx context.Context, uncapped []string, since time.Time, n int) (askers, channels []invocations.CapUsed, err error) {
	max := safecast.IntToInt32(n)
	a, err := s.q(ctx).BusiestAskers(ctx, gen.BusiestAskersParams{Since: since, Uncapped: uncapped, Max: max})
	if err != nil {
		return nil, nil, err
	}
	c, err := s.q(ctx).BusiestChannels(ctx, gen.BusiestChannelsParams{Since: since, Uncapped: uncapped, Max: max})
	if err != nil {
		return nil, nil, err
	}
	askers = all(a, func(r gen.BusiestAskersRow) invocations.CapUsed {
		return invocations.CapUsed{ID: r.ID, Used: int(r.Used)}
	})
	channels = all(c, func(r gen.BusiestChannelsRow) invocations.CapUsed {
		return invocations.CapUsed{ID: r.ID, Used: int(r.Used)}
	})
	return askers, channels, nil
}
