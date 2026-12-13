// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Store keeps the hooks and the confirmations; internal/modules/assistant/internal/postgres
// implements it. A lookup that finds nothing returns assistant.ErrNotFound.
type Store interface {
	// Hooks returns the hooks of one scope and owner (zero for the
	// organization), oldest first.
	Hooks(ctx context.Context, scope Scope, owner uuid.UUID) ([]Hook, error)
	// Owners counts the hooks of each owner of a scope, the most first.
	Owners(ctx context.Context, scope Scope) ([]Owner, error)
	// Bound returns the hooks a run passes: the organization's, the
	// assistant's, and the channel's or the person's of s.
	Bound(ctx context.Context, s runs.RunScope) ([]Hook, error)
	Hook(ctx context.Context, id uuid.UUID) (Hook, error)
	// InsertHook stores h; assistant.ErrConflict when its scope and owner
	// have a hook of that name.
	InsertHook(ctx context.Context, h Hook, ch assistant.Event) error
	// ReplaceHook stores h in place of the hook of its scope, owner and
	// name, if there is one, in one transaction.
	ReplaceHook(ctx context.Context, h Hook, ch assistant.Event) error
	// Policy returns the organization's trust policy, DefaultPolicy when
	// it set none; SetPolicy stores it with its change event.
	Policy(ctx context.Context) (Policy, error)
	SetPolicy(ctx context.Context, p Policy, ch assistant.Event) error
	DeleteHook(ctx context.Context, id uuid.UUID, ch assistant.Event) error
	// PendingConfirmations returns the person's pending confirmations
	// that have not expired at t, oldest first.
	PendingConfirmations(ctx context.Context, personID uuid.UUID, t time.Time) ([]runs.Confirmation, error)
	Confirmation(ctx context.Context, id uuid.UUID) (runs.Confirmation, error)
	// Decide moves a pending confirmation to state, with whether the
	// person let its script read the run's channel, enqueues the job of its
	// answer again and tells its person, in one transaction; false when it
	// was no longer pending.
	Decide(ctx context.Context, c runs.Confirmation, state runs.ConfirmationState, readGranted bool, at time.Time) (bool, error)
	// Spend marks a confirmed call's yes (ConfirmedBy) used at t; false
	// when there is none, or it was used already.
	Spend(ctx context.Context, id uuid.UUID, t time.Time) (bool, error)
	// UseWithin counts a call a trust rule lets run within its caps
	// (runs.TrustUses); the api alone writes the count.
	UseWithin(ctx context.Context, rule uuid.UUID, at time.Time, external int, caps runs.Caps) (bool, runs.Caps, error)
	// ConfirmationsBy returns every confirmation a person was asked for,
	// oldest first.
	ConfirmationsBy(ctx context.Context, personID uuid.UUID) ([]runs.Confirmation, error)
	// ErasePerson deletes a person's rules and decided confirmations and
	// ends their pending ones at t, naming nobody, in one transaction.
	ErasePerson(ctx context.Context, personID uuid.UUID, t time.Time) error
}

// Channels tells who owns a channel, one or a batch of at most
// channels.MaxChannelLookup (Channels leaves out those the caller does not
// read); the chat service answers it.
type Channels interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	Channels(ctx context.Context, ids []uuid.UUID) ([]chat.ChannelView, error)
}

// Assistants tells whether the caller manages an assistant; the
// assistant service answers it.
type Assistants interface {
	Managed(ctx context.Context, id uuid.UUID) (assistant.Assistant, error)
}

// Audit records changes of hooks and the people's decisions.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Audience names the topics of whoever manages what is bound to a scope
// and owner; the skills service answers it (skills.Service.Audience).
type Audience func(ctx context.Context, scope Scope, owner uuid.UUID) ([]string, error)

// Ports are what the service works on.
type Ports struct {
	Store      Store
	Channels   Channels
	Assistants Assistants
	Audit      Audit
	// Audience tells who hears of a hook's change; nil tells nobody (the
	// work role, which changes none).
	Audience Audience
	// Now is the clock, time.Now when nil.
	Now func() time.Time
	// Demo is demo mode (DEMO_MODE): nothing is bound to a channel, as a
	// visitor's channel goes when the visit ends.
	Demo bool
}

// Service manages hooks and decides confirmations. Admins manage the
// organization's hooks, a channel's owners and admins the channel's, each
// person their own, whoever manages an assistant its. A hook one may not
// manage answers assistant.ErrNotFound; a lower scope cannot remove a
// higher one's, and a chain lets no hook lift another's denial.
type Service struct {
	store      Store
	channels   Channels
	assistants Assistants
	audit      Audit
	audience   Audience
	now        func() time.Time
	demo       bool
}

// NewService returns the service on its ports.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	return &Service{store: p.Store, channels: p.Channels, assistants: p.Assistants, audit: p.Audit, audience: p.Audience, now: p.Now, demo: p.Demo}
}

// Filter picks the hooks to list: of a scope and, but for the
// organization, its owner.
type Filter struct {
	Scope   Scope
	OwnerID uuid.UUID
}

// Hooks lists the hooks of a scope the caller manages, in the order a
// chain runs them.
func (s *Service) Hooks(ctx context.Context, f Filter) ([]Hook, error) {
	owner, err := s.manages(ctx, f.Scope, f.OwnerID)
	if err != nil {
		return nil, err
	}
	list, err := s.store.Hooks(ctx, f.Scope, owner)
	if err != nil {
		return nil, err
	}
	return NewChain(list).hooks, nil
}

// Owner is a channel or an assistant with how many hooks it holds.
type Owner struct {
	ID    uuid.UUID
	Hooks int
}

// Owners lists the channels or assistants (scope) that hold hooks and
// that the caller manages, the most hooks first, so a page lists where
// rules are without asking each channel.
func (s *Service) Owners(ctx context.Context, scope Scope) ([]Owner, error) {
	if scope != ScopeChannel && scope != ScopeAssistant {
		return nil, invalid("scope", "channel or assistant")
	}
	all, err := s.store.Owners(ctx, scope)
	if err != nil {
		return nil, err
	}
	if scope == ScopeChannel {
		return s.managedChannels(ctx, all)
	}
	out := make([]Owner, 0, len(all))
	for _, o := range all {
		_, err := s.manages(ctx, scope, o.ID)
		switch {
		case err == nil:
			out = append(out, o)
		case errors.Is(err, assistant.ErrNotFound), errors.Is(err, assistant.ErrForbidden), errors.Is(err, assistant.ErrInvalidInput):
		default:
			return nil, err
		}
	}
	return out, nil
}

// managedChannels keeps the channels among owners whose hooks the caller
// manages, as managesChannel decides, looking them up a batch at a time:
// an organization may hold hooks in hundreds of channels.
func (s *Service) managedChannels(ctx context.Context, owners []Owner) ([]Owner, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Owner, 0, len(owners))
	for part := range slices.Chunk(owners, channels.MaxChannelLookup) {
		ids := make([]uuid.UUID, len(part))
		for i, o := range part {
			ids[i] = o.ID
		}
		views, err := s.channels.Channels(ctx, ids)
		if err != nil {
			return nil, err
		}
		managed := map[uuid.UUID]bool{}
		for _, c := range views {
			managed[c.ID] = c.Kind != chat.KindDirect && !c.Encrypted && (c.Role == chat.RoleOwner || p.ActsAsAdmin())
		}
		out = append(out, slices.DeleteFunc(slices.Clone(part), func(o Owner) bool { return !managed[o.ID] })...)
	}
	return out, nil
}

// Create stores a hook of a scope the caller manages.
func (s *Service) Create(ctx context.Context, h Hook) (Hook, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Hook{}, err
	}
	if s.demo && h.Scope == ScopeChannel {
		return Hook{}, fmt.Errorf("%w: a channel's hook is off on a demo instance", assistant.ErrForbidden)
	}
	if h.OwnerID, err = s.manages(ctx, h.Scope, h.OwnerID); err != nil {
		return Hook{}, err
	}
	if err := h.check(); err != nil {
		return Hook{}, err
	}
	if err := s.trusts(ctx, p, &h); err != nil {
		return Hook{}, err
	}
	return s.insert(ctx, p, h)
}

// insert stores a checked hook: a trust rule in place of its scope's
// rule of the same name, so choosing a level again renews it.
func (s *Service) insert(ctx context.Context, p identity.Principal, h Hook) (Hook, error) {
	existing, err := s.store.Hooks(ctx, h.Scope, h.OwnerID)
	if err != nil {
		return Hook{}, err
	}
	replaces := h.Action == ActionTrust && slices.ContainsFunc(existing, func(e Hook) bool { return e.Name == h.Name })
	if len(existing) >= maxPerScope && !replaces {
		return Hook{}, fmt.Errorf("%w: a scope holds at most %d hooks", assistant.ErrConflict, maxPerScope)
	}
	h.ID, h.CreatedBy, h.CreatedAt = uuid.NewV7(), p.UserID, s.now()
	ch, err := s.changed(ctx, h)
	if err != nil {
		return Hook{}, err
	}
	insert := s.store.InsertHook
	if replaces {
		insert = s.store.ReplaceHook
	}
	if err := insert(ctx, h, ch); err != nil {
		return Hook{}, err
	}
	s.record(ctx, audit.AssistantHookCreated, h)
	return h, nil
}

// Delete removes a hook the caller manages. Removing a trust rule
// narrows what assistants do, so a key may; removing any other rule (a
// denial, a confirmation, an allowlist, a redaction or a cap) lets them
// do more, so it needs a browser session, as creating a trust rule does
// (ADR 0031).
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	h, err := s.store.Hook(ctx, id)
	if err != nil {
		return err
	}
	if _, err := s.manages(ctx, h.Scope, h.OwnerID); err != nil {
		return assistant.ErrNotFound
	}
	if p, err := identity.PrincipalFrom(ctx); err != nil || p.ViaKey() && h.Action != ActionTrust {
		return cmp.Or(err, fmt.Errorf("%w: removing a rule that limits assistants needs a browser session", assistant.ErrForbidden))
	}
	ch, err := s.changed(ctx, h)
	if err != nil {
		return err
	}
	if err := s.store.DeleteHook(ctx, id, ch); err != nil {
		return err
	}
	s.record(ctx, audit.AssistantHookDeleted, h)
	return nil
}

// Chain implements assistant.Hooks: the run's hooks, with no caller to
// check, for the work role's answers.
func (s *Service) Chain(ctx context.Context, rs runs.RunScope) (runs.Chain, error) {
	list, err := s.store.Bound(ctx, rs)
	if err != nil {
		return nil, err
	}
	policy, err := s.store.Policy(ctx)
	if err != nil {
		return nil, err
	}
	return NewChain(list).Under(policy, s.now()), nil
}

// Applying are the hooks a run of scope applies, in the order its chain
// runs them, for the view of what an assistant can do; it checks no
// caller, its caller decided which scopes the asker may see.
func (s *Service) Applying(ctx context.Context, rs runs.RunScope) ([]Hook, error) {
	list, err := s.store.Bound(ctx, rs)
	if err != nil {
		return nil, err
	}
	return NewChain(list).hooks, nil
}

// Manages reports whether the caller manages the hooks of scope and
// owner, and so may read them in full: their names, targets and patterns.
func (s *Service) Manages(ctx context.Context, scope Scope, owner uuid.UUID) bool {
	_, err := s.manages(ctx, scope, owner)
	return err == nil
}

// manages checks that the caller manages the hooks of scope and owner,
// and returns the owner as stored: zero for the organization, the caller
// for a person.
func (s *Service) manages(ctx context.Context, scope Scope, owner uuid.UUID) (uuid.UUID, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return uuid.UUID{}, err
	}
	switch scope {
	case ScopeOrganization:
		return uuid.UUID{}, forbiddenUnless(p.ActsAsAdmin())
	case ScopePerson:
		if owner != (uuid.UUID{}) && owner != p.UserID {
			return uuid.UUID{}, assistant.ErrNotFound
		}
		return p.UserID, nil
	case ScopeChannel:
		return owner, s.managesChannel(ctx, p, owner)
	case ScopeAssistant:
		_, err = s.assistants.Managed(ctx, owner)
		return owner, err
	default:
		return uuid.UUID{}, invalid("scope", "organization, channel, person or assistant")
	}
}

// managesChannel lets a channel's owners and admins manage its hooks. A
// direct or end-to-end encrypted conversation has none: a direct one's
// runs are the person's, an encrypted one's never reach a model.
func (s *Service) managesChannel(ctx context.Context, p identity.Principal, id uuid.UUID) error {
	c, err := s.channels.Channel(ctx, id)
	if errors.Is(err, chat.ErrNotFound) || errors.Is(err, chat.ErrForbidden) {
		return assistant.ErrNotFound
	}
	if err != nil {
		return err
	}
	if c.Kind == chat.KindDirect || c.Encrypted {
		return invalid("ownerId", "a channel that is not direct or end-to-end encrypted")
	}
	return forbiddenUnless(c.Role == chat.RoleOwner || p.ActsAsAdmin())
}

// changed is hook.changed for whoever manages h's scope.
func (s *Service) changed(ctx context.Context, h Hook) (assistant.Event, error) {
	ev := assistant.Event{Type: assistant.HookChanged, ID: h.ID, Scope: string(h.Scope), OwnerID: h.OwnerID}
	if s.audience == nil {
		return ev, nil
	}
	topics, err := s.audience(ctx, h.Scope, h.OwnerID)
	ev.Topics = topics
	return ev, err
}

func forbiddenUnless(ok bool) error {
	if ok {
		return nil
	}
	return assistant.ErrForbidden
}

// record audits a change of a hook by its rule, never by what it matched
// in a call.
func (s *Service) record(ctx context.Context, action audit.Action, h Hook) {
	p, _ := identity.PrincipalFrom(ctx)
	s.audit.Record(ctx, audit.Entry{
		Action: action, Target: "assistant-hooks/" + h.ID.String(), Actor: p.UserID, Outcome: audit.OutcomeSuccess,
		Details: map[string]string{
			"scope": string(h.Scope), "owner": h.OwnerID.String(), "name": h.Name, "action": string(h.Action),
			"tools": strings.Join(h.Tools, ","), "targets": strings.Join(h.Targets, ","), "mode": string(h.Mode),
			"priority": strconv.Itoa(h.Priority),
		},
	})
}
