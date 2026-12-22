// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the groups module's data in its PostgreSQL
// schema "groups", through the queries sqlc generates into gen. Events go
// into rho-kit's outbox in the transaction of their change.
package postgres

import (
	"context"
	"embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

//go:embed rights.txt
var rightsFiles embed.FS

// Rights holds what the api's login may do in the schema
// (module.Schema.Rights).
func Rights() fs.FS { return rightsFiles }

// Migrations returns the module's migrations for the migrate role.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic("groups/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store implements groups.Store.
type Store struct {
	pool   *pgxbackend.Pool
	events *outbox.Writer
}

// NewStore returns a store on pool that writes events through events.
func NewStore(pool *pgxbackend.Pool, events *outbox.Writer) *Store {
	return &Store{pool: pool, events: events}
}

var _ groups.Store = (*Store)(nil)

// InTx implements groups.Store: fn runs in a transaction carried by its ctx,
// or in a savepoint of the caller's (rho-kit's Pool.InTx).
func (s *Store) InTx(ctx context.Context, fn func(context.Context, groups.Store) error) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// Emit implements groups.Store: identifiers only, as identity writes its
// directory's events.
func (s *Store) Emit(ctx context.Context, groupID uuid.UUID) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("groups/postgres: Emit outside InTx")
	}
	payload, err := json.Marshal(map[string]string{"type": groups.EventUpdated, "groupId": groupID.String()}, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	err = s.events.Write(ctx, outbox.Live(identity.DirectoryTopic, groups.EventUpdated, payload))
	if err != nil {
		return fmt.Errorf("write event: %w", err)
	}
	return nil
}

// Insert implements groups.Store.
func (s *Store) Insert(ctx context.Context, g groups.Group) error {
	return handleTaken(s.q(ctx).InsertGroup(ctx, gen.InsertGroupParams{
		ID: g.ID, Handle: g.Handle, DisplayName: g.DisplayName, CreatedBy: g.CreatedBy, CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt,
		ManagedBy: g.ManagedBy, ExternalID: optional(g.ExternalID),
	}))
}

// errHandleTaken is ErrConflict, naming the field.
var errHandleTaken = fmt.Errorf("%w: handle: another group has it", identity.ErrConflict)

// errExternalTaken is ErrConflict for a provider's id of another group.
var errExternalTaken = fmt.Errorf("%w: externalId: another group of the provider has it", identity.ErrConflict)

// errClaimTaken is ErrConflict for a claim another group of the
// provider has; errOneManager for a group SCIM manages.
var (
	errClaimTaken = fmt.Errorf("%w: claim: another group of the provider has it", identity.ErrConflict)
	errOneManager = fmt.Errorf("%w: the group is managed by SCIM or a claim already", identity.ErrConflict)
)

// handleTaken turns the unique handle's violation into errHandleTaken,
// and the provider's id's into errExternalTaken.
func handleTaken(err error) error {
	pg, ok := errors.AsType[*pgconn.PgError](err)
	if !ok {
		return err
	}
	if known, ok := violated[pg.Code+" "+pg.ConstraintName]; ok {
		return known
	}
	return err
}

// violated are the errors of the constraints a change may break, by
// SQLSTATE and constraint.
var violated = map[string]error{
	"23505 groups_handle_key":  errHandleTaken,
	"23505 groups_external":    errExternalTaken,
	"23505 groups_claim":       errClaimTaken,
	"23514 groups_one_manager": errOneManager,
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.ErrNotFound
	}
	return err
}

// ByID implements groups.Store.
func (s *Store) ByID(ctx context.Context, id uuid.UUID) (groups.Group, error) {
	g, err := s.q(ctx).GroupByID(ctx, id)
	return toGroup(g), notFound(err)
}

// ByIDs implements groups.Store.
func (s *Store) ByIDs(ctx context.Context, ids []uuid.UUID) ([]groups.Group, error) {
	rows, err := s.q(ctx).GroupsByIDs(ctx, ids)
	return toGroups(rows), err
}

// ForUpdate implements groups.Store.
func (s *Store) ForUpdate(ctx context.Context, id uuid.UUID) (groups.Group, error) {
	g, err := s.q(ctx).GroupForUpdate(ctx, id)
	return toGroup(g), notFound(err)
}

// All implements groups.Store.
func (s *Store) All(ctx context.Context) ([]groups.Group, error) {
	rows, err := s.q(ctx).ListGroups(ctx)
	return toGroups(rows), err
}

func toGroups(rows []gen.GroupsGroup) []groups.Group {
	out := make([]groups.Group, len(rows))
	for i, g := range rows {
		out[i] = toGroup(g)
	}
	return out
}

func toGroup(g gen.GroupsGroup) groups.Group {
	out := groups.Group{ID: g.ID, Handle: g.Handle, DisplayName: g.DisplayName, CreatedBy: g.CreatedBy, CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt,
		ManagedBy: g.ManagedBy, ClaimProvider: g.ClaimProvider}
	if g.ExternalID != nil {
		out.ExternalID = *g.ExternalID
	}
	if g.ClaimProvider != nil && g.Claim != nil {
		out.Claim = *g.Claim
	}
	return out
}

// Managed implements groups.Store: the total counts apart from the page,
// so an empty page (SCIM's count=0, a start past the end) still has it.
func (s *Store) Managed(ctx context.Context, providerID uuid.UUID, q groups.ManagedQuery) ([]groups.Group, int, error) {
	name, external := optional(q.DisplayName), optional(q.ExternalID)
	rows, err := s.q(ctx).ManagedGroupsPage(ctx, gen.ManagedGroupsPageParams{
		ProviderID: &providerID, DisplayName: name, ExternalID: external,
		Skip: safecast.IntToInt32(q.Offset), Take: safecast.IntToInt32(q.Limit),
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q(ctx).CountManagedGroups(ctx, gen.CountManagedGroupsParams{ProviderID: &providerID, DisplayName: name, ExternalID: external})
	return toGroups(rows), int(total), err
}

// Update implements groups.Store.
func (s *Store) Update(ctx context.Context, g groups.Group) error {
	return handleTaken(s.q(ctx).UpdateGroup(ctx, gen.UpdateGroupParams{
		ID: g.ID, Handle: g.Handle, DisplayName: g.DisplayName, ExternalID: optional(g.ExternalID), UpdatedAt: g.UpdatedAt,
	}))
}

// Delete implements groups.Store.
func (s *Store) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := s.q(ctx).DeleteGroup(ctx, id)
	return err
}

// AddMember implements groups.Store.
func (s *Store) AddMember(ctx context.Context, groupID, userID uuid.UUID, at time.Time) (bool, error) {
	n, err := s.q(ctx).InsertGroupMember(ctx, gen.InsertGroupMemberParams{GroupID: groupID, UserID: userID, AddedAt: at})
	return n > 0, err
}

// RemoveMember implements groups.Store.
func (s *Store) RemoveMember(ctx context.Context, groupID, userID uuid.UUID) (bool, error) {
	n, err := s.q(ctx).DeleteGroupMember(ctx, gen.DeleteGroupMemberParams{GroupID: groupID, UserID: userID})
	return n > 0, err
}

// CountMembers implements groups.Store.
func (s *Store) CountMembers(ctx context.Context, groupID uuid.UUID) (int, error) {
	n, err := s.q(ctx).CountGroupMembers(ctx, groupID)
	return int(n), err
}

// Members implements groups.Store.
func (s *Store) Members(ctx context.Context, groupIDs []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error) {
	existing, err := s.q(ctx).GroupsByIDs(ctx, groupIDs)
	if err != nil {
		return nil, err
	}
	rows, err := s.q(ctx).GroupMembers(ctx, groupIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID][]uuid.UUID, len(existing))
	for _, g := range existing {
		out[g.ID] = []uuid.UUID{}
	}
	for _, r := range rows {
		out[r.GroupID] = append(out[r.GroupID], r.UserID)
	}
	return out, nil
}

// EraseMember implements groups.Store, in one transaction.
func (s *Store) EraseMember(ctx context.Context, userID uuid.UUID, created bool) error {
	erase := func(q *gen.Queries) error {
		if created {
			if err := q.DeleteGroupsCreatedBy(ctx, userID); err != nil {
				return err
			}
		}
		return q.DeleteMembershipsOf(ctx, userID)
	}
	return s.pool.InTx(ctx, func(ctx context.Context) error { return erase(s.q(ctx)) })
}

// EmitMembers implements groups.Store: on each person's own topic, which a
// module hears from (module.Provides.Emits).
func (s *Store) EmitMembers(ctx context.Context, groupID uuid.UUID, added bool, userIDs ...uuid.UUID) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("groups/postgres: EmitMembers outside InTx")
	}
	kind := groups.EventMemberRemoved
	if added {
		kind = groups.EventMemberAdded
	}
	entries := make([]outbox.Entry, len(userIDs))
	for i, userID := range userIDs {
		payload, err := json.Marshal(map[string]string{"type": kind, "groupId": groupID.String(), "userId": userID.String()}, json.Deterministic(true))
		if err != nil {
			return fmt.Errorf("encode event: %w", err)
		}
		entries[i] = outbox.Live(identity.UserTopic(userID), kind, payload)
	}
	if err := s.events.Write(ctx, entries...); err != nil {
		return fmt.Errorf("write the members' events: %w", err)
	}
	return nil
}

// Share implements groups.Store.
func (s *Store) Share(ctx context.Context, id uuid.UUID) (groups.Group, error) {
	g, err := s.q(ctx).GroupForShare(ctx, id)
	return toGroup(g), notFound(err)
}

// MemberSince implements groups.Store.
func (s *Store) MemberSince(ctx context.Context, groupID, userID uuid.UUID) (time.Time, bool, error) {
	at, err := s.q(ctx).GroupMemberSince(ctx, gen.GroupMemberSinceParams{GroupID: groupID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return at, err == nil, err
}

// SetClaim implements groups.Store.
func (s *Store) SetClaim(ctx context.Context, id uuid.UUID, provider *uuid.UUID, claim string, at time.Time) error {
	rows, err := s.q(ctx).SetGroupClaim(ctx, gen.SetGroupClaimParams{ID: id, ClaimProvider: provider, Claim: optional(claim), UpdatedAt: at})
	if err != nil {
		return handleTaken(err)
	}
	if rows == 0 {
		return identity.ErrNotFound
	}
	return nil
}

// ClaimGroups implements groups.Store.
func (s *Store) ClaimGroups(ctx context.Context, providerID uuid.UUID) ([]groups.Group, error) {
	rows, err := s.q(ctx).ClaimGroupsForUpdate(ctx, &providerID)
	return toGroups(rows), err
}

// ManagedOf implements groups.Store.
func (s *Store) ManagedOf(ctx context.Context, providerID, userID uuid.UUID) ([]groups.Group, error) {
	rows, err := s.q(ctx).ManagedGroupsOfForUpdate(ctx, gen.ManagedGroupsOfForUpdateParams{ProviderID: &providerID, UserID: userID})
	return toGroups(rows), err
}
