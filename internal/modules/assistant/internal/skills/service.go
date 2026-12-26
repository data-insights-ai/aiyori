// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package skills

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Store keeps the skills and their files; internal/modules/assistant/internal/postgres
// implements it. A lookup that finds nothing returns
// assistant.ErrNotFound. Each write stores its event (skill.updated) in
// its transaction, so other screens hear of exactly what was committed.
type Store interface {
	// InsertSkill stores s with its files; assistant.ErrConflict when its
	// scope holds a skill of that name already.
	InsertSkill(ctx context.Context, s Skill, files []File, ev assistant.Event) error
	// ReplaceSkill puts s's manifest, digest and files in place of the
	// stored ones, keeping the approved digest, while these have the digest
	// was; assistant.ErrConflict otherwise and as for InsertSkill.
	ReplaceSkill(ctx context.Context, s Skill, was string, files []File, ev assistant.Event) error
	// ApproveSkill records the approval of digest, if it is still the
	// skill's; assistant.ErrConflict otherwise.
	ApproveSkill(ctx context.Context, id uuid.UUID, digest string, by uuid.UUID, at time.Time, ev assistant.Event) error
	DeleteSkill(ctx context.Context, id uuid.UUID, ev assistant.Event) error
	Skill(ctx context.Context, id uuid.UUID) (Skill, error)
	// Skills lists the skills of scope, of the owners named (every owner
	// of the scope for nil), by name.
	Skills(ctx context.Context, scope Scope, owners []uuid.UUID) ([]Skill, error)
	// Files are a skill's files by path.
	Files(ctx context.Context, id uuid.UUID) ([]File, error)
	// ApprovedSkills lists the skills of the organization and of the
	// scopes named whose files are the approved ones.
	ApprovedSkills(ctx context.Context, s runs.SkillScopes) ([]Skill, error)
	// SkillOfSource is the skill a connector imported from the SKILL.md at
	// uri; assistant.ErrNotFound when it imported none.
	SkillOfSource(ctx context.Context, connectorID uuid.UUID, uri string) (Skill, error)
	// DeleteSkillsOfSource removes the skills a connector imported, with
	// their files, and writes eventOf each one it removed in the same
	// transaction; none is no error and writes nothing. eventOf cannot
	// fail, so the deletion never waits on its telling.
	DeleteSkillsOfSource(ctx context.Context, connectorID uuid.UUID, eventOf func(Skill) assistant.Event) error
}

// Channels tells the caller's role in a channel and its members' roles,
// whose owners hear of its skills; chat.Service answers it as the caller,
// so a channel they may not read is chat.ErrNotFound.
type Channels interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	Members(ctx context.Context, id uuid.UUID) ([]chat.Member, error)
	// OwnerIDs are a channel's owners, read without a caller.
	OwnerIDs(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error)
}

// Assistants loads an assistant the caller may change; assistant.Service
// answers it (ErrNotFound for one they may not see, ErrForbidden for one
// they may not change).
type Assistants interface {
	Managed(ctx context.Context, id uuid.UUID) (assistant.Assistant, error)
	// OwnerOf is an assistant's owner, read without a caller.
	OwnerOf(ctx context.Context, id uuid.UUID) (*uuid.UUID, error)
}

// Admins lists the enabled admins, who hear of every skill's change;
// identity.Service answers it.
type Admins interface {
	AdminIDs(ctx context.Context) ([]uuid.UUID, error)
}

// Audit records the changes of skills; the audit service answers it.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Service manages skills: the organization's for admins, a channel's for
// its owners and admins, a person's for that person and admins, an
// assistant's for whoever manages the assistant. A skill with scripts
// only an admin approves. An admin reads, approves and deletes a
// person's skill but never replaces it, which would change that
// person's private answers. It also answers assistant.Skills for runs.
type Service struct {
	store      Store
	channels   Channels
	assistants Assistants
	admins     Admins
	audit      Audit
	now        func() time.Time
	demo       bool
	logger     *slog.Logger
}

// Ports are the ports a Service works on; Now is time.Now when nil.
type Ports struct {
	Store      Store
	Channels   Channels
	Assistants Assistants
	Admins     Admins
	Audit      Audit
	Now        func() time.Time
	// Logger logs whom a change could not be told to; nil discards it.
	Logger *slog.Logger
	// Demo is demo mode (DEMO_MODE): nothing is bound to a channel, as a
	// visitor's channel goes when the visit ends.
	Demo bool
}

// NewService returns the service on its ports. The work role, which only
// reads skills for runs, needs only the store.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Logger == nil {
		p.Logger = slog.New(slog.DiscardHandler)
	}
	return &Service{store: p.Store, channels: p.Channels, assistants: p.Assistants, admins: p.Admins, audit: p.Audit, now: p.Now, demo: p.Demo, logger: p.Logger}
}

// Manages checks that p may manage what is bound to scope and owner, the
// skills and the connectors alike: ErrForbidden, ErrNotFound, or
// ErrInvalidInput for a scope or channel that binds none.
func (s *Service) Manages(ctx context.Context, p identity.Principal, scope Scope, owner uuid.UUID) error {
	switch scope {
	case ScopeOrganization:
		return forbiddenUnless(p.ActsAsAdmin())
	case ScopeChannel:
		return s.managesChannel(ctx, p, owner)
	case ScopePerson:
		return forbiddenUnless(owner == p.UserID || p.ActsAsAdmin())
	case ScopeAssistant:
		_, err := s.assistants.Managed(ctx, owner)
		return err
	default:
		return invalidScope()
	}
}

// managesChannel lets a channel's owners and admins manage its skills; a
// direct or end-to-end encrypted conversation has none, since no
// assistant reads one for a mention with its channel's skills.
func (s *Service) managesChannel(ctx context.Context, p identity.Principal, id uuid.UUID) error {
	c, err := s.bindingChannel(ctx, id)
	if err != nil {
		return err
	}
	return forbiddenUnless(c.Role == chat.RoleOwner || p.ActsAsAdmin())
}

// bindingChannel is the channel id as the caller reads it, when it binds
// skills: a direct or end-to-end encrypted conversation binds none
// (ErrInvalidInput).
func (s *Service) bindingChannel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error) {
	c, err := s.channels.Channel(ctx, id)
	if errors.Is(err, chat.ErrNotFound) {
		return chat.ChannelView{}, assistant.ErrNotFound
	}
	if err != nil {
		return chat.ChannelView{}, err
	}
	if c.Kind == chat.KindDirect || c.Encrypted {
		return chat.ChannelView{}, fmt.Errorf("%w: ownerId: a channel that is not direct or end-to-end encrypted", assistant.ErrInvalidInput)
	}
	return c, nil
}

// Writers are who may write what is bound to scope and owner, found
// without a caller but for a channel, which the caller reads: the person;
// a channel's owners or an assistant's owner, else the admins; the admins
// for the organization. A channel that binds no skills is
// ErrInvalidInput (bindingChannel).
func (s *Service) Writers(ctx context.Context, scope Scope, owner uuid.UUID) ([]uuid.UUID, error) {
	switch scope {
	case ScopeOrganization, ScopePerson, ScopeAssistant:
	case ScopeChannel:
		if _, err := s.bindingChannel(ctx, owner); err != nil {
			return nil, err
		}
	default:
		return nil, invalidScope()
	}
	out, err := s.scopeOwners(ctx, Skill{Scope: scope, OwnerID: owner})
	if err != nil {
		return nil, err
	}
	if len(out) == 0 && scope != ScopePerson && s.admins != nil {
		if out, err = s.admins.AdminIDs(ctx); err != nil {
			return nil, fmt.Errorf("list the admins: %w", err)
		}
	}
	out = slices.Clone(out)
	slices.SortFunc(out, func(a, b uuid.UUID) int { return a.Compare(b) })
	return slices.Compact(out), nil
}

func invalidScope() error {
	return fmt.Errorf("%w: scope: organization, channel, person or assistant", assistant.ErrInvalidInput)
}

// refuseChannelInDemo refuses, in demo mode, a skill bound to a channel.
func (s *Service) refuseChannelInDemo(scope Scope) error {
	if s.demo && scope == ScopeChannel {
		return fmt.Errorf("%w: a channel's skill is off on a demo instance", assistant.ErrForbidden)
	}
	return nil
}

func forbiddenUnless(ok bool) error {
	if ok {
		return nil
	}
	return assistant.ErrForbidden
}

// event is skill.updated for whoever manages the skill (Audience).
func (s *Service) event(ctx context.Context, skill Skill) (assistant.Event, error) {
	topics, err := s.Audience(ctx, skill.Scope, skill.OwnerID)
	return assistant.Event{Type: assistant.SkillUpdated, ID: skill.ID, Scope: string(skill.Scope), OwnerID: skill.OwnerID, Topics: topics}, err
}

// Audience are the topics of whoever manages what is bound to scope and
// owner, skills and connectors alike: the admins, and the channel's
// owners (not its members, who may not read what is bound to it), the
// person, or the assistant's owner.
func (s *Service) Audience(ctx context.Context, scope Scope, owner uuid.UUID) ([]string, error) {
	var topics []string
	if s.admins != nil {
		admins, err := s.admins.AdminIDs(ctx)
		if err != nil {
			return nil, fmt.Errorf("list the admins: %w", err)
		}
		for _, id := range admins {
			topics = append(topics, chat.UserTopic(id))
		}
	}
	switch scope {
	case ScopeChannel:
		members, err := s.channels.Members(ctx, owner)
		if err != nil {
			return nil, fmt.Errorf("list the channel's owners: %w", err)
		}
		for _, m := range members {
			if m.Role == chat.RoleOwner {
				topics = append(topics, chat.UserTopic(m.UserID))
			}
		}
	case ScopePerson:
		topics = append(topics, chat.UserTopic(owner))
	case ScopeAssistant:
		a, err := s.assistants.Managed(ctx, owner)
		if err != nil {
			return nil, err
		}
		if a.OwnerID != nil {
			topics = append(topics, chat.UserTopic(*a.OwnerID))
		}
	}
	slices.Sort(topics)
	return slices.Compact(topics), nil
}

// systemEvent is skill's change for whoever manages its scope, found
// without a caller (a removal heard from the outbox has none). It never
// fails: whoever cannot be found is logged and left out, the admins
// still told, so the change it tells never waits on its telling.
func (s *Service) systemEvent(ctx context.Context, skill Skill) assistant.Event {
	ev := assistant.Event{Type: assistant.SkillUpdated, ID: skill.ID, Scope: string(skill.Scope), OwnerID: skill.OwnerID}
	if s.admins != nil {
		admins, err := s.admins.AdminIDs(ctx)
		if err != nil {
			s.logger.WarnContext(ctx, "the admins are not told of a skill's change", slog.String("skill", skill.ID.String()), slog.Any("error", err))
		}
		for _, id := range admins {
			ev.Topics = append(ev.Topics, chat.UserTopic(id))
		}
	}
	owners, err := s.scopeOwners(ctx, skill)
	if err != nil {
		s.logger.WarnContext(ctx, "only the admins are told of a skill's change",
			slog.String("skill", skill.ID.String()), slog.String("scope", string(skill.Scope)), slog.Any("error", err))
	}
	for _, id := range owners {
		ev.Topics = append(ev.Topics, chat.UserTopic(id))
	}
	slices.Sort(ev.Topics)
	ev.Topics = slices.Compact(ev.Topics)
	return ev
}

// scopeOwners are who manage skill's scope besides the admins, found
// without a caller.
func (s *Service) scopeOwners(ctx context.Context, skill Skill) ([]uuid.UUID, error) {
	switch skill.Scope {
	case ScopeChannel:
		if s.channels == nil {
			return nil, nil
		}
		return s.channels.OwnerIDs(ctx, skill.OwnerID)
	case ScopePerson:
		return []uuid.UUID{skill.OwnerID}, nil
	case ScopeAssistant:
		if s.assistants == nil {
			return nil, nil
		}
		owner, err := s.assistants.OwnerOf(ctx, skill.OwnerID)
		if err != nil || owner == nil {
			return nil, err
		}
		return []uuid.UUID{*owner}, nil
	}
	return nil, nil
}

// record notes a change of the caller after it was saved: the skill's
// scope, owner, name, digest and declarations, never its files.
func (s *Service) record(ctx context.Context, action audit.Action, skill Skill) {
	if s.audit == nil {
		return
	}
	p, _ := identity.PrincipalFrom(ctx) // every caller checked it
	details := map[string]string{
		"scope": string(skill.Scope), "owner": ownerText(skill), "name": skill.Name, "digest": skill.Digest,
		"network": string(skill.Network), "scripts": boolText(skill.Scripts), "resources": resourcesText(skill.Resources),
		"api": string(skill.API),
	}
	if skill.Source != nil {
		details["connector"] = skill.Source.ConnectorID.String()
	}
	s.audit.Record(ctx, audit.Entry{Action: action, Target: "skills/" + skill.ID.String(), Actor: p.UserID, KeyID: p.KeyID, Details: details})
}

func ownerText(skill Skill) string {
	if skill.Scope == ScopeOrganization {
		return string(ScopeOrganization)
	}
	return skill.OwnerID.String()
}

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
