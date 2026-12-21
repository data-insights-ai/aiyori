// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ErrKeyNotAllowed: an API key called an operation outside its scopes, or
// one that needs a browser session. Its text names what is missing, so an
// agent can ask for the right key.
var ErrKeyNotAllowed = errors.New("identity: the API key may not call this operation")

// ErrGuestNotAllowed: a guest called an operation not open to guests
// (x-guests, docs/explanation/guests.md), by session or key.
var ErrGuestNotAllowed = errors.New("identity: closed to guests")

// Scope is one scope an API key can carry: its area (the tag), level
// (read or write), the group its area shows in (the tag's x-scope-group;
// administration for an area's admin scopes) and the roles whose keys
// may carry it.
type Scope struct {
	Name        string
	Description string
	Area        string
	Level       string
	Group       string
	Roles       []identity.Role
}

type rule struct {
	// scopes are what a key needs one of (api.Scopes); operation the
	// ordinary scope of its area and level, which a key's admin rights are
	// checked against.
	scopes    []string
	operation string
	apiKey    bool
	// channels: a key limited to channels may call it (x-channels).
	channels bool
	// guests: a guest may call it (x-guests, docs/explanation/guests.md).
	guests bool
	// compliance: only a compliance account may call it (x-permission).
	compliance bool
	// also are the scopes its service checks on top for part of what it
	// does (x-also-scopes): a key holds them only for that operation.
	also []string
	// any are scopes that each let a key call it in place of scope
	// (x-any-scopes): a collection over the modules' data, whose service
	// lets each reach its own module's part.
	any []string
}

// Scopes are what API keys may do, read from the contract: every tag has
// "<tag>:read" (GET) and "<tag>:write" (other methods), and an area where
// admins may more "<tag>:admin-read" and "<tag>:admin-write", an admin
// account's only: operations with x-permission admin need those, and
// x-admin-rights names the levels at which a tag's other operations let
// admins do more (moderating, managing what others own). x-api-key false
// keeps an operation
// to browser sessions, and only operations with x-channels true are open
// to a key limited to channels (ADR 0009). Only operations with x-guests
// true are open to a guest, by session or key (docs/explanation/guests.md). An operation's
// x-also-scopes are scopes its service checks on top, for part of what it
// does (approving an assistant's call). A scope that grants no operation
// a key may call, alone or on top, is not one; the provisioning
// group's are, as the routes outside the contract that check them
// (SCIM) grant them, but nobody chooses them (Offered).
type Scopes struct {
	list  []Scope
	rules map[string]rule
	// ownerRead records each operation a connected tool calls with its
	// owner's memberships (WithOwnerReads); nil records none.
	ownerRead func(ctx context.Context, p identity.Principal, operationID string)
}

// WithOwnerReads is s recording with record each operation a connected
// MCP tool calls reading for its owner (docs/explanation/mcp-oauth.md).
func (s *Scopes) WithOwnerReads(record func(ctx context.Context, p identity.Principal, operationID string)) *Scopes {
	c := *s
	c.ownerRead = record
	return &c
}

// The groups a tag's x-scope-group may name; provisioning is the
// server's own.
const provisioning = "provisioning"

// administration is the group of every area's admin scopes.
const administration = "administration"

var scopeGroups = []string{"conversations", "integrations", administration, provisioning}

var levels = []string{"read", "write"}

// everyone are the roles whose keys may carry a scope open to all.
var everyone = []identity.Role{identity.RoleAdmin, identity.RoleMember, identity.RoleCompliance, identity.RoleGuest}

// LoadScopes derives the scopes from the embedded contract.
func LoadScopes() (*Scopes, error) {
	spec, err := api.GetSpec()
	if err != nil {
		return nil, fmt.Errorf("load the API contract: %w", err)
	}
	s := &Scopes{rules: map[string]rule{}}
	for _, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			r, err := ruleOf(method, op)
			if err != nil {
				return nil, err
			}
			s.rules[op.OperationID] = r
		}
	}
	var admin []Scope
	for _, tag := range spec.Tags {
		ordinary, admins, err := s.tagScopes(tag)
		if err != nil {
			return nil, err
		}
		s.list = append(s.list, ordinary...)
		admin = append(admin, admins...)
	}
	s.list = append(s.list, admin...)
	if err := s.checkRuntimeScopes(); err != nil {
		return nil, err
	}
	for id, r := range s.rules {
		for _, also := range append(slices.Clone(r.also), r.any...) {
			if !slices.ContainsFunc(s.list, func(sc Scope) bool { return sc.Name == also }) {
				return nil, fmt.Errorf("operation %s: x-also-scopes or x-any-scopes names %q, no tag's scope", id, also)
			}
		}
	}
	return s, nil
}

// tagScopes are a tag's ordinary scopes and its admin scopes.
func (s *Scopes) tagScopes(tag *openapi3.Tag) (ordinary, admin []Scope, err error) {
	group, _ := tag.Extensions["x-scope-group"].(string)
	if !slices.Contains(scopeGroups, group) {
		return nil, nil, fmt.Errorf("tag %s needs x-scope-group, one of %v", tag.Name, scopeGroups)
	}
	rights, err := adminRights(tag.Name, tag.Extensions["x-admin-rights"])
	if err != nil {
		return nil, nil, err
	}
	for _, level := range levels {
		name := tag.Name + ":" + level
		roles, grants := s.rolesOf(name)
		if group == provisioning {
			roles, grants = everyone, true
		}
		if grants {
			ordinary = append(ordinary, Scope{name, tag.Description, tag.Name, level, group, roles})
		}
		if s.adminGrants(name, slices.Contains(rights, level)) {
			admin = append(admin, Scope{api.AdminScope(name), tag.Description, tag.Name, level, administration, []identity.Role{identity.RoleAdmin}})
		}
	}
	return ordinary, admin, nil
}

// adminRights reads a tag's x-admin-rights: the levels, read or write, at
// which its operations without x-permission admin let admins do more.
func adminRights(tag string, ext any) ([]string, error) {
	if ext == nil {
		return nil, nil
	}
	list, _ := ext.([]any)
	out := make([]string, 0, len(list))
	for _, v := range list {
		level, _ := v.(string)
		if !slices.Contains(levels, level) {
			return nil, fmt.Errorf("tag %s: x-admin-rights lists %v; only %v", tag, v, levels)
		}
		out = append(out, level)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("tag %s: x-admin-rights lists no level", tag)
	}
	return out, nil
}

// adminGrants reports whether the admin scope that goes with the ordinary
// scope grants something a key may call: an x-permission admin operation
// that needs it, or with rights (x-admin-rights) an operation of that
// area and level.
func (s *Scopes) adminGrants(scope string, rights bool) bool {
	for _, r := range s.rules {
		if r.apiKey && (slices.Contains(r.scopes, api.AdminScope(scope)) || rights && r.operation == scope) {
			return true
		}
	}
	return false
}

// rolesOf returns the roles whose keys may carry scope, and false when it
// grants no operation a key may call: only a compliance account when
// every one of them is the compliance role's, else every role.
func (s *Scopes) rolesOf(scope string) ([]identity.Role, bool) {
	grants, compliance := false, true
	for _, r := range s.rules {
		if r.apiKey && (slices.Contains(r.scopes, scope) || slices.Contains(r.also, scope)) {
			grants = true
			compliance = compliance && r.compliance
		}
	}
	if compliance {
		return []identity.Role{identity.RoleCompliance}, grants
	}
	return everyone, grants
}

// Names returns every scope's name, for identity.Settings.Scopes.
func (s *Scopes) Names() []string {
	names := make([]string, len(s.list))
	for i, scope := range s.list {
		names[i] = scope.Name
	}
	return names
}

// Roles returns the roles whose keys may carry each scope, for
// identity.Settings.ScopeRoles.
func (s *Scopes) Roles() map[string][]identity.Role {
	roles := make(map[string][]identity.Role, len(s.list))
	for _, scope := range s.list {
		roles[scope.Name] = scope.Roles
	}
	return roles
}

// Provisioning returns the provisioning group's scope names, for
// identity.Settings.ProvisioningScopes: only a connection's key carries them.
func (s *Scopes) Provisioning() []string {
	var names []string
	for _, scope := range s.list {
		if scope.Group == provisioning {
			names = append(names, scope.Name)
		}
	}
	return names
}

// Offered returns the scopes a person may choose for a key: all but the
// provisioning group's.
func (s *Scopes) Offered() []Scope {
	return slices.DeleteFunc(slices.Clone(s.list), func(scope Scope) bool { return scope.Group == provisioning })
}

// Middleware refuses a guest every operation not open to guests, and an
// API key an operation its scopes do not cover. Another browser session
// passes; the service checks roles for everyone.
func (s *Scopes) Middleware() api.StrictMiddlewareFunc {
	return func(next api.StrictHandlerFunc, operationID string) api.StrictHandlerFunc {
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
			ctx, err := s.check(ctx, operationID)
			if err != nil {
				return nil, err
			}
			return next(ctx, w, r, request)
		}
	}
}

// check refuses what the caller may not call and returns ctx with a
// key's caller in the operation's area and level, the one place a key's
// admin rights get theirs (identity.Principal.ForOperation): every
// operation passes here, over HTTP and as MCP's, A2A's or AG-UI's step.
func (s *Scopes) check(ctx context.Context, operationID string) (context.Context, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return ctx, nil
	}
	r, ok := s.rules[operationID]
	if p.Guest() && !r.guests { // an unknown operation too
		return nil, fmt.Errorf("%w: %s", ErrGuestNotAllowed, operationID)
	}
	if !p.ViaKey() {
		return ctx, nil
	}
	switch {
	case !ok: // fail closed for an operation the contract does not know
		return nil, fmt.Errorf("%w: unknown operation", ErrKeyNotAllowed)
	case !r.apiKey:
		return nil, fmt.Errorf("%w: %s needs a browser session", ErrKeyNotAllowed, operationID)
	case p.Limited() && !r.channels:
		return nil, fmt.Errorf("%w: %s is not open to a key limited to channels", ErrKeyNotAllowed, operationID)
	case !r.allows(p):
		has := strings.Join(slices.Sorted(slices.Values(p.Scopes)), ", ")
		return nil, fmt.Errorf("%w: %s needs the scope %s; the key has %s", ErrKeyNotAllowed, operationID, r.needs(), has)
	}
	// A connected tool its owner lets read reads with the owner's
	// memberships, within what was lent; everything else runs as the tool.
	held, operation := r.acting(p)
	if owner, lent := p.AsOwner(held); lent && (!owner.Limited() || r.channels) {
		if s.ownerRead != nil {
			s.ownerRead(ctx, owner, operationID)
		}
		return identity.WithPrincipal(ctx, owner), nil
	}
	return identity.WithPrincipal(ctx, p.ForOperation(operation)), nil
}

// scopeNames reads operation id's extension name (x-also-scopes,
// x-any-scopes): none, or a list of scope names. Anything else is a
// contract error, so a scope is never dropped unnoticed.
func scopeNames(id, name string, ext any) ([]string, error) {
	if ext == nil {
		return nil, nil
	}
	list, ok := ext.([]any)
	out := make([]string, 0, len(list))
	for _, v := range list {
		name, isName := v.(string)
		if !isName || name == "" {
			ok = false
			break
		}
		out = append(out, name)
	}
	if !ok || len(out) == 0 {
		return nil, fmt.Errorf("operation %s: %s is %v; it lists scope names", id, name, ext)
	}
	return out, nil
}

// Permits reports whether the caller of ctx may call operationID by its
// rights alone: what Middleware lets through, before any service asks
// about the one thing it serves.
func (s *Scopes) Permits(ctx context.Context, operationID string) bool {
	_, err := s.check(ctx, operationID)
	return err == nil
}

// ruleOf is what a key needs to call op, read from its extensions.
func ruleOf(method string, op *openapi3.Operation) (rule, error) {
	if len(op.Tags) != 1 {
		return rule{}, fmt.Errorf("operation %s needs exactly one tag", op.OperationID)
	}
	also, err := scopeNames(op.OperationID, "x-also-scopes", op.Extensions["x-also-scopes"])
	if err != nil {
		return rule{}, err
	}
	anyOf, err := scopeNames(op.OperationID, "x-any-scopes", op.Extensions["x-any-scopes"])
	if err != nil {
		return rule{}, err
	}
	if err := runtimeAreas(op); err != nil {
		return rule{}, err
	}
	return rule{
		scopes: api.Scopes(method, op), operation: api.OperationScope(method, op),
		apiKey: op.Extensions["x-api-key"] != false, channels: op.Extensions["x-channels"] == true,
		guests: op.Extensions["x-guests"] == true, compliance: op.Extensions["x-permission"] == "compliance",
		also: also, any: anyOf,
	}, nil
}

// allows is whether p's scopes let it call the operation: one of its
// scopes, or one of x-any-scopes.
func (r rule) allows(p identity.Principal) bool {
	return slices.ContainsFunc(r.scopes, p.Allows) || slices.ContainsFunc(r.any, p.Allows)
}

// needs names the scopes that let a key call the operation.
func (r rule) needs() string {
	return strings.Join(append(slices.Clone(r.scopes), r.any...), " or ")
}

// acting is the scope p calls with and the area it acts in. An operation
// on an agent of either runtime acts in the area of the scope the key
// holds; its service acts in the agent's runtime's. A key let in by
// x-any-scopes acts as one with the tag's scope.
func (r rule) acting(p identity.Principal) (held, operation string) {
	held = r.scopes[max(slices.IndexFunc(r.scopes, p.Allows), 0)]
	if len(r.scopes) > 1 {
		return held, held
	}
	return held, r.operation
}
