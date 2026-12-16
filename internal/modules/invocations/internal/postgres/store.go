// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the invocations module's data in its PostgreSQL
// schema "invocations", through the queries sqlc generates into gen.
package postgres

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/postgres/gen"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

//go:embed rights.txt rights-work.txt
var rightsFiles embed.FS

// Rights holds what the api's login (rights.txt) and the work role's
// (rights-work.txt) may do in the schema (module.Schema.Rights).
func Rights() fs.FS { return rightsFiles }

// Migrations returns the module's migrations for the migrate role.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic("invocations/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store implements invocations.Store.
type Store struct {
	pool *pgxbackend.Pool
}

// NewStore returns a store on pool.
func NewStore(pool *pgxbackend.Pool) *Store { return &Store{pool: pool} }

var _ invocations.Store = (*Store)(nil)

// InTx implements invocations.Store: fn runs in a transaction carried by
// its ctx, or in a savepoint of the caller's (rho-kit's Pool.InTx).
func (s *Store) InTx(ctx context.Context, fn func(context.Context, invocations.Store) error) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// LockHolds implements invocations.Store.
func (s *Store) LockHolds(ctx context.Context) error { return s.q(ctx).LockHolds(ctx) }

// OpenInvocation implements invocations.Store.
func (s *Store) OpenInvocation(ctx context.Context, i invocations.Invocation) error {
	p := gen.OpenInvocationParams{
		ID: i.ID, AgentID: i.AgentID, AskerID: i.AskerID, ChannelID: i.ChannelID,
		MessageID: nullID(i.MessageID), ReplyID: nullID(i.ReplyID), Trigger: string(i.Trigger), Hops: safecast.IntToInt32(i.Hops),
		GrantReach: string(i.Grant.Reach), GrantDocuments: i.Grant.Documents, Runtime: string(i.Runtime), Host: i.Host,
		Outcome: nullText(string(i.Outcome)), CreatedAt: i.CreatedAt, ClosedAt: nullTime(i.ClosedAt),
		Member: i.Member, ThreadRootID: nullID(i.ThreadRootID),
	}
	if i.Cost != nil {
		p.CostUsd = pgtype.Float8{Float64: *i.Cost, Valid: true}
	}
	return s.q(ctx).OpenInvocation(ctx, p)
}

// AskedBy implements invocations.Store.
func (s *Store) AskedBy(ctx context.Context, person uuid.UUID) ([]invocations.Invocation, error) {
	rows, err := s.q(ctx).AskedBy(ctx, person)
	return all(rows, invocation), err
}

// InvocationsOf implements invocations.Store.
func (s *Store) InvocationsOf(ctx context.Context, agents []uuid.UUID) ([]invocations.Invocation, error) {
	rows, err := s.q(ctx).InvocationsOf(ctx, ids(agents))
	return all(rows, invocation), err
}

func invocation(r gen.InvocationsInvocation) invocations.Invocation {
	i := invocations.Invocation{
		ID: r.ID, AgentID: r.AgentID, AskerID: r.AskerID, ChannelID: r.ChannelID,
		MessageID: idOf(r.MessageID), ReplyID: idOf(r.ReplyID), Trigger: invocations.Trigger(r.Trigger), Hops: int(r.Hops),
		Grant:   invocations.Grant{Reach: invocations.Reach(r.GrantReach), Documents: r.GrantDocuments},
		Runtime: invocations.Runtime(r.Runtime), Host: r.Host, CreatedAt: r.CreatedAt, ClosedAt: timeOf(r.ClosedAt),
		Member: r.Member, ThreadRootID: idOf(r.ThreadRootID),
	}
	if r.Outcome != nil {
		i.Outcome = invocations.Outcome(*r.Outcome)
	}
	if cost, err := r.CostUsd.Float64Value(); err == nil && cost.Valid {
		i.Cost = &cost.Float64
	}
	return i
}

// SetPolicy implements invocations.Store.
func (s *Store) SetPolicy(ctx context.Context, p invocations.Policy) error {
	return s.q(ctx).SetPolicy(ctx, gen.SetPolicyParams{
		ChannelID: p.ChannelID, AgentID: p.AgentID, GrantReach: string(p.Grant.Reach), GrantDocuments: p.Grant.Documents,
		SetBy: p.SetBy, SetAt: p.SetAt,
	})
}

// PoliciesSetBy implements invocations.Store.
func (s *Store) PoliciesSetBy(ctx context.Context, person uuid.UUID) ([]invocations.Policy, error) {
	rows, err := s.q(ctx).PoliciesSetBy(ctx, person)
	return all(rows, func(r gen.InvocationsPolicy) invocations.Policy {
		return invocations.Policy{
			ChannelID: r.ChannelID, AgentID: r.AgentID, SetBy: r.SetBy, SetAt: r.SetAt,
			Grant: invocations.Grant{Reach: invocations.Reach(r.GrantReach), Documents: r.GrantDocuments},
		}
	}), err
}

// ForgetPolicySetters implements invocations.Store.
func (s *Store) ForgetPolicySetters(ctx context.Context, people []uuid.UUID, held records.HeldScope) error {
	return s.q(ctx).ForgetPolicySetters(ctx, gen.ForgetPolicySettersParams{
		People: ids(people), Custodians: ids(held.Custodians), HeldChannels: ids(held.Channels)})
}

// SayYes implements invocations.Store.
func (s *Store) SayYes(ctx context.Context, c invocations.Consent) error {
	return s.q(ctx).SayYes(ctx, gen.SayYesParams{ChannelID: c.ChannelID, AgentID: c.AgentID, MemberID: c.MemberID, SaidAt: c.SaidAt})
}

// ConsentsOf implements invocations.Store.
func (s *Store) ConsentsOf(ctx context.Context, person uuid.UUID) ([]invocations.Consent, error) {
	rows, err := s.q(ctx).ConsentsOf(ctx, person)
	return all(rows, func(r gen.InvocationsConsent) invocations.Consent {
		return invocations.Consent{ChannelID: r.ChannelID, AgentID: r.AgentID, MemberID: r.MemberID, SaidAt: r.SaidAt, ErasedAt: timeOf(r.ErasedAt)}
	}), err
}

// EraseConsents implements invocations.Store.
func (s *Store) EraseConsents(ctx context.Context, people []uuid.UUID, held records.HeldScope, at time.Time) error {
	q := s.q(ctx)
	if err := q.DeleteConsents(ctx, gen.DeleteConsentsParams{
		People: ids(people), Custodians: ids(held.Custodians), HeldChannels: ids(held.Channels)}); err != nil {
		return err
	}
	return q.KeepErasedConsents(ctx, gen.KeepErasedConsentsParams{
		People: ids(people), Custodians: ids(held.Custodians), HeldChannels: ids(held.Channels), At: &at})
}

// SwitchOff implements invocations.Store.
func (s *Store) SwitchOff(ctx context.Context, sw invocations.Switch) error {
	return s.q(ctx).SwitchOff(ctx, gen.SwitchOffParams{ChannelID: sw.ChannelID, OffBy: sw.OffBy, OffAt: sw.OffAt})
}

// SwitchesOffBy implements invocations.Store.
func (s *Store) SwitchesOffBy(ctx context.Context, person uuid.UUID) ([]invocations.Switch, error) {
	rows, err := s.q(ctx).SwitchesOffBy(ctx, person)
	return all(rows, func(r gen.InvocationsSwitch) invocations.Switch {
		return invocations.Switch{ChannelID: r.ChannelID, OffBy: r.OffBy, OffAt: r.OffAt}
	}), err
}

// ForgetSwitchers implements invocations.Store.
func (s *Store) ForgetSwitchers(ctx context.Context, people []uuid.UUID, held records.HeldScope) error {
	return s.q(ctx).ForgetSwitchers(ctx, gen.ForgetSwitchersParams{
		People: ids(people), Custodians: ids(held.Custodians), HeldChannels: ids(held.Channels)})
}

// ShowNotice implements invocations.Store.
func (s *Store) ShowNotice(ctx context.Context, n invocations.Notice) error {
	return s.q(ctx).ShowNotice(ctx, gen.ShowNoticeParams{PersonID: n.PersonID, AgentID: n.AgentID, Host: n.Host, ShownAt: n.ShownAt})
}

// NoticesOf implements invocations.Store.
func (s *Store) NoticesOf(ctx context.Context, person uuid.UUID) ([]invocations.Notice, error) {
	rows, err := s.q(ctx).NoticesOf(ctx, person)
	return all(rows, func(r gen.InvocationsNotice) invocations.Notice {
		return invocations.Notice{PersonID: r.PersonID, AgentID: r.AgentID, Host: r.Host, ShownAt: r.ShownAt}
	}), err
}

// DeleteNotices implements invocations.Store.
func (s *Store) DeleteNotices(ctx context.Context, person uuid.UUID) error {
	return s.q(ctx).DeleteNotices(ctx, person)
}

// OptIn implements invocations.Store.
func (s *Store) OptIn(ctx context.Context, e invocations.Envelope) error {
	return s.q(ctx).OptIn(ctx, gen.OptInParams{AgentID: e.AgentID, Version: safecast.IntToInt32(e.Version), OptedInBy: e.OptedInBy, OptedInAt: e.OptedInAt})
}

// EnvelopesOptedInBy implements invocations.Store.
func (s *Store) EnvelopesOptedInBy(ctx context.Context, person uuid.UUID) ([]invocations.Envelope, error) {
	rows, err := s.q(ctx).EnvelopesOptedInBy(ctx, person)
	return all(rows, func(r gen.InvocationsEnvelope) invocations.Envelope {
		return invocations.Envelope{AgentID: r.AgentID, Version: int(r.Version), OptedInBy: r.OptedInBy, OptedInAt: r.OptedInAt}
	}), err
}

// ForgetOptIns implements invocations.Store.
func (s *Store) ForgetOptIns(ctx context.Context, person uuid.UUID) error {
	return s.q(ctx).ForgetOptIns(ctx, person)
}

// ForgetAskers implements invocations.Store.
func (s *Store) ForgetAskers(ctx context.Context, people []uuid.UUID, held records.HeldScope) error {
	return s.q(ctx).ForgetAskers(ctx, gen.ForgetAskersParams{People: ids(people), Custodians: ids(held.Custodians), HeldChannels: ids(held.Channels)})
}

// ForgetAskersBefore implements invocations.Store.
func (s *Store) ForgetAskersBefore(ctx context.Context, before time.Time, held records.HeldScope, limit int) (int, error) {
	n, err := s.q(ctx).ForgetAskersBefore(ctx, gen.ForgetAskersBeforeParams{
		Before: before, Custodians: ids(held.Custodians), HeldChannels: ids(held.Channels), Batch: int64(limit),
	})
	return int(n), err
}

// ids is never nil: pgx sends a nil slice as NULL, and "NOT x = ANY(NULL)"
// matches no row where an empty list must match every row.
func ids(list []uuid.UUID) []uuid.UUID {
	if list == nil {
		return []uuid.UUID{}
	}
	return list
}

func all[R, T any](rows []R, to func(R) T) []T {
	out := make([]T, len(rows))
	for i, r := range rows {
		out[i] = to(r)
	}
	return out
}

func nullID(id uuid.UUID) *uuid.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return &id
}

func idOf(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.UUID{}
	}
	return *id
}

func nullText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func timeOf(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// CloseInvocation implements invocations.Store.
func (s *Store) CloseInvocation(ctx context.Context, id uuid.UUID, outcome invocations.Outcome, at time.Time) (bool, error) {
	n, err := s.q(ctx).CloseInvocation(ctx, gen.CloseInvocationParams{ID: id, Outcome: nullText(string(outcome)), At: at})
	return n > 0, err
}

// OpenHops implements invocations.Store.
func (s *Store) OpenHops(ctx context.Context, agent, channel uuid.UUID) ([]int, error) {
	rows, err := s.q(ctx).OpenHops(ctx, gen.OpenHopsParams{Agent: agent, Channel: channel})
	return all(rows, func(h int32) int { return int(h) }), err
}

// IssueHandle implements invocations.Store.
func (s *Store) IssueHandle(ctx context.Context, h invocations.Handle) error {
	return s.q(ctx).IssueHandle(ctx, gen.IssueHandleParams{InvocationID: h.InvocationID, TokenHash: h.TokenHash, ExpiresAt: h.ExpiresAt})
}

// HandleByHash implements invocations.Store.
func (s *Store) HandleByHash(ctx context.Context, hash []byte) (invocations.Handle, invocations.Invocation, error) {
	r, err := s.q(ctx).HandleByHash(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return invocations.Handle{}, invocations.Invocation{}, invocations.ErrNotFound
	}
	if err != nil {
		return invocations.Handle{}, invocations.Invocation{}, err
	}
	h := r.InvocationsHandle
	out := invocations.Handle{InvocationID: h.InvocationID, TokenHash: h.TokenHash, ExpiresAt: h.ExpiresAt, EndedAt: timeOf(h.EndedAt)}
	if h.EndReason != nil {
		out.EndReason = invocations.EndReason(*h.EndReason)
	}
	return out, invocation(r.InvocationsInvocation), nil
}

// EndHandles implements invocations.Store.
func (s *Store) EndHandles(ctx context.Context, scope invocations.HandleScope, reason invocations.EndReason, at time.Time) (int, error) {
	if scope.Empty() {
		return 0, nil
	}
	n, err := s.q(ctx).EndHandles(ctx, gen.EndHandlesParams{
		At: at, Reason: nullText(string(reason)), Every: scope.Every,
		Invocation: nullID(scope.Invocation), Message: nullID(scope.Message), Agent: nullID(scope.Agent),
		Channel: nullID(scope.Channel), Asker: nullID(scope.Asker),
	})
	return int(n), err
}

// OpenWithoutMembership implements invocations.Store.
func (s *Store) OpenWithoutMembership(ctx context.Context, agent, channel uuid.UUID) ([]invocations.Invocation, error) {
	rows, err := s.q(ctx).OpenWithoutMembership(ctx, gen.OpenWithoutMembershipParams{Agent: agent, Channel: channel})
	return all(rows, invocation), err
}

// CloseInvocationOfReply implements invocations.Store.
func (s *Store) CloseInvocationOfReply(ctx context.Context, reply uuid.UUID, outcome invocations.Outcome, at time.Time) (uuid.UUID, bool, error) {
	id, err := s.q(ctx).CloseInvocationOfReply(ctx, gen.CloseInvocationOfReplyParams{Reply: &reply, Outcome: nullText(string(outcome)), At: at})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.UUID{}, false, nil
	}
	return id, err == nil, err
}

// Rules implements invocations.Store.
func (s *Store) Rules(ctx context.Context, channel, agent uuid.UUID) (invocations.Rules, error) {
	q := s.q(ctx)
	var r invocations.Rules
	var err error
	if r.Workspace, err = q.MentionWithoutMembership(ctx); err != nil {
		return r, err
	}
	if r.SwitchedOff, err = q.SwitchedOff(ctx, channel); err != nil {
		return r, err
	}
	rows, err := q.PolicyOf(ctx, gen.PolicyOfParams{Channel: channel, Agent: agent})
	if len(rows) > 0 {
		r.Policy = &invocations.Grant{Reach: invocations.Reach(rows[0].GrantReach), Documents: rows[0].GrantDocuments}
	}
	if err != nil {
		return r, err
	}
	yeses, err := q.YesesTo(ctx, gen.YesesToParams{Channel: channel, Agent: agent})
	r.Yeses = all(yeses, func(y gen.YesesToRow) invocations.Yes { return invocations.Yes{Member: y.MemberID, Erased: y.Erased} })
	return r, err
}

// NamedPeople implements invocations.Store.
func (s *Store) NamedPeople(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).NamedPeople(ctx, gen.NamedPeopleParams{After: after, Page: int64(limit)})
}

// EnvelopeOf implements invocations.Store.
func (s *Store) EnvelopeOf(ctx context.Context, agent uuid.UUID) (invocations.Envelope, bool, error) {
	rows, err := s.q(ctx).EnvelopeOf(ctx, agent)
	if err != nil || len(rows) == 0 {
		return invocations.Envelope{}, false, err
	}
	r := rows[0]
	return invocations.Envelope{AgentID: r.AgentID, Version: int(r.Version), OptedInBy: r.OptedInBy, OptedInAt: r.OptedInAt}, true, nil
}

// AddCost implements invocations.Store.
func (s *Store) AddCost(ctx context.Context, reply uuid.UUID, cost float64) error {
	return s.q(ctx).AddCost(ctx, gen.AddCostParams{Reply: &reply, Cost: cost})
}

// HandleOf implements invocations.Store.
func (s *Store) HandleOf(ctx context.Context, invocation uuid.UUID) (invocations.Handle, bool, error) {
	rows, err := s.q(ctx).HandleOf(ctx, invocation)
	if err != nil || len(rows) == 0 {
		return invocations.Handle{}, false, err
	}
	return handle(rows[0]), true, nil
}

func handle(h gen.InvocationsHandle) invocations.Handle {
	out := invocations.Handle{InvocationID: h.InvocationID, TokenHash: h.TokenHash, ExpiresAt: h.ExpiresAt, EndedAt: timeOf(h.EndedAt)}
	if h.EndReason != nil {
		out.EndReason = invocations.EndReason(*h.EndReason)
	}
	return out
}

// RetokenHandle implements invocations.Store.
func (s *Store) RetokenHandle(ctx context.Context, invocation uuid.UUID, hash []byte) (bool, error) {
	n, err := s.q(ctx).RetokenHandle(ctx, gen.RetokenHandleParams{Invocation: invocation, Hash: hash})
	return n > 0, err
}

// Invocation implements invocations.Store.
func (s *Store) Invocation(ctx context.Context, id uuid.UUID) (invocations.Invocation, error) {
	rows, err := s.q(ctx).InvocationByID(ctx, id)
	if err != nil {
		return invocations.Invocation{}, err
	}
	if len(rows) == 0 {
		return invocations.Invocation{}, invocations.ErrNotFound
	}
	return invocation(rows[0]), nil
}

// OpenExternalOf implements invocations.Store.
func (s *Store) OpenExternalOf(ctx context.Context, message uuid.UUID) ([]invocations.Invocation, error) {
	rows, err := s.q(ctx).OpenExternalOf(ctx, &message)
	return all(rows, invocation), err
}

// CloseOpenExternal implements invocations.Store.
func (s *Store) CloseOpenExternal(ctx context.Context, agent uuid.UUID, outcome invocations.Outcome, at time.Time) ([]uuid.UUID, error) {
	o := string(outcome)
	return s.q(ctx).CloseOpenExternal(ctx, gen.CloseOpenExternalParams{
		Outcome: &o, At: at, Every: agent == (uuid.UUID{}), Agent: nullID(agent),
	})
}

// CloseLapsed implements invocations.Store.
func (s *Store) CloseLapsed(ctx context.Context, at time.Time) ([]uuid.UUID, error) {
	return s.q(ctx).CloseLapsed(ctx, at)
}
