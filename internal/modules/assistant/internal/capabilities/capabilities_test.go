// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package capabilities_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/capabilities"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// world is one assistant Ada sees, #general she is a member of and
// #board she is not, and skills, rules and connectors of every scope.
type world struct {
	ada, bob, helper, general, board, google uuid.UUID
	asked                                    []connectors.Run
	askers                                   []uuid.UUID
	ids                                      map[string]uuid.UUID
}

func newWorld() *world {
	return &world{
		ada: uuid.NewV7(), bob: uuid.NewV7(), helper: uuid.NewV7(), general: uuid.NewV7(), board: uuid.NewV7(), google: uuid.NewV7(),
		ids: map[string]uuid.UUID{},
	}
}

// id is a skill's id, the same on every read as in the store.
func (w *world) id(name string) uuid.UUID {
	if _, ok := w.ids[name]; !ok {
		w.ids[name] = uuid.NewV7()
	}
	return w.ids[name]
}

func (w *world) Assistant(_ context.Context, id uuid.UUID) (assistant.Assistant, error) {
	if id != w.helper {
		return assistant.Assistant{}, assistant.ErrNotFound
	}
	return assistant.Assistant{
		ID: id, Instructions: "Be brief.", Web: true,
		Connectors: assistant.ConnectorLimit{Limited: true, Connectors: []uuid.UUID{w.google}},
	}, nil
}

func (*world) OrganizationInstructions(context.Context) (string, error) { return "Be kind.", nil }

func (w *world) Channel(_ context.Context, id uuid.UUID) (chat.ChannelView, error) {
	switch id {
	case w.general:
		return chat.ChannelView{ID: id, Role: chat.RoleMember}, nil
	case w.board:
		return chat.ChannelView{ID: id}, nil // readable, no member
	}
	return chat.ChannelView{}, chat.ErrNotFound
}

func (w *world) Members(_ context.Context, id uuid.UUID) ([]chat.Member, error) {
	return []chat.Member{{ChannelID: id, UserID: w.ada}, {ChannelID: id, UserID: w.bob}}, nil
}

// Directory has Bob as a guest.
func (w *world) Directory(context.Context) ([]identity.Person, error) {
	return []identity.Person{{ID: w.ada, Role: identity.RoleMember}, {ID: w.bob, Role: identity.RoleGuest}}, nil
}

func (w *world) InScopes(_ context.Context, s runs.SkillScopes) ([]skills.Skill, error) {
	all := []skills.Skill{
		{ID: w.id("tone"), Scope: skills.ScopeOrganization, Name: "tone", Digest: "d", ApprovedDigest: "d"},
		{ID: w.id("draft"), Scope: skills.ScopeOrganization, Name: "draft", Digest: "d2"},
		{ID: w.id("mine"), Scope: skills.ScopePerson, OwnerID: s.PersonID, Name: "mine", Digest: "d", ApprovedDigest: "d"},
	}
	if s.ChannelID != (uuid.UUID{}) {
		all = append(all, skills.Skill{ID: w.id("release"), Scope: skills.ScopeChannel, OwnerID: s.ChannelID, Name: "release", Digest: "d", ApprovedDigest: "d"})
	}
	return all, nil
}

func (w *world) Applicable(ctx context.Context, s runs.SkillScopes) ([]runs.SkillCard, error) {
	all, _ := w.InScopes(ctx, s)
	var out []runs.SkillCard
	for _, sk := range all {
		if sk.Approved() && (sk.Scope != skills.ScopePerson || s.PersonID != (uuid.UUID{})) && (sk.Scope != skills.ScopePerson || s.ChannelID == (uuid.UUID{})) {
			out = append(out, runs.SkillCard{ID: sk.ID, Name: sk.Name})
		}
	}
	return out, nil
}

// Manages lets admins manage the organization's skills and everyone
// their own.
func (*world) Manages(_ context.Context, p identity.Principal, scope skills.Scope, owner uuid.UUID) error {
	if scope == skills.ScopeOrganization && p.ActsAsAdmin() || scope == skills.ScopePerson && owner == p.UserID {
		return nil
	}
	return assistant.ErrForbidden
}

// hookRules answers the hooks' Manages as Manages does the skills'.
type hookRules struct{ *world }

func (h hookRules) Manages(ctx context.Context, scope hooks.Scope, owner uuid.UUID) bool {
	p, _ := identity.PrincipalFrom(ctx)
	return h.world.Manages(ctx, p, skills.Scope(scope), owner) == nil
}

func (w *world) Applying(_ context.Context, rs runs.RunScope) ([]hooks.Hook, error) {
	out := []hooks.Hook{{ID: uuid.NewV7(), Scope: hooks.ScopeOrganization, Name: "No sends", Action: hooks.ActionDeny, Tools: []string{"send"}, Pattern: "secret"}}
	if rs.PersonID != (uuid.UUID{}) {
		out = append(out, hooks.Hook{ID: uuid.NewV7(), Scope: hooks.ScopePerson, OwnerID: rs.PersonID, Name: "Mine", Action: hooks.ActionConfirm})
	}
	if rs.AskerID != (uuid.UUID{}) {
		out = append(out, hooks.Hook{ID: uuid.NewV7(), Scope: hooks.ScopePerson, OwnerID: rs.AskerID, Name: "always: send", Action: hooks.ActionTrust,
			Tools: []string{"send"}, Trust: hooks.Trust{Level: runs.LevelTool}})
	}
	return out, nil
}

func (w *world) Available(_ context.Context, r connectors.Run, asker uuid.UUID) ([]connectors.Available, error) {
	w.asked, w.askers = append(w.asked, r), append(w.askers, asker)
	return []connectors.Available{{
		Server:       connectors.Server{ID: w.google, Title: "Google", Kind: connectors.KindBuiltin},
		Availability: connectors.AvailableActive, Needs: []string{identity.ScopeDriveRead},
		Mine: []connectors.Connection{{Account: "ada@example.org", Accesses: []string{"drive"}}},
	}}, nil
}

func (w *world) service() *capabilities.Service {
	return capabilities.NewService(capabilities.Ports{Assistants: w, Channels: w, People: w, Skills: w, Hooks: hookRules{w}, Connectors: w})
}

func as(id uuid.UUID, scopes ...string) context.Context {
	return asRole(id, identity.RoleMember, scopes...)
}

func asRole(id uuid.UUID, role identity.Role, scopes ...string) context.Context {
	p := identity.Principal{UserID: id, Role: role}
	if scopes != nil {
		p.KeyID, p.Scopes = uuid.NewV7(), scopes
	}
	return identity.WithPrincipal(context.Background(), p)
}

func reasonOf[T any](items []T, name func(T) string, reason func(T) capabilities.Reason, want string) capabilities.Reason {
	i := slices.IndexFunc(items, func(t T) bool { return name(t) == want })
	if i < 0 {
		return ""
	}
	return reason(items[i])
}

func skill(v capabilities.View, name string) capabilities.Reason {
	return reasonOf(v.Skills, func(s capabilities.Skill) string { return s.Name }, func(s capabilities.Skill) capabilities.Reason { return s.Reason }, name)
}

func rule(v capabilities.View, name string) capabilities.Reason {
	return reasonOf(v.Hooks, func(h capabilities.Hook) string { return h.Name }, func(h capabilities.Hook) capabilities.Reason { return h.Reason }, name)
}

// In a direct conversation the caller's own skills and rules apply, the
// connectors are asked for their own connections only, as a guest's when
// the caller is one, and each item says why it is active or not.
func TestADirectConversationShowsTheCallersOwnSetup(t *testing.T) {
	t.Parallel()
	w := newWorld()
	v, err := w.service().View(as(w.ada), w.helper, uuid.UUID{})
	if err != nil {
		t.Fatal(err)
	}
	if !v.OrganizationInstructions || v.Instructions != "Be brief." || len(v.Rules) == 0 {
		t.Errorf("view %+v", v)
	}
	if skill(v, "tone") != capabilities.Active || skill(v, "mine") != capabilities.Active {
		t.Errorf("skills %+v", v.Skills)
	}
	if rule(v, "Mine") != capabilities.Active {
		t.Errorf("rules %+v", v.Hooks)
	}
	for _, s := range v.Switches {
		if (s.Name == "web") != (s.Reason == capabilities.Active) {
			t.Errorf("switch %+v", s)
		}
	}
	if len(w.askers) != 1 || w.askers[0] != w.ada || w.asked[0].PersonID != w.ada || !w.asked[0].Limited || w.asked[0].Only[0] != w.google {
		t.Errorf("connectors asked for %v %+v", w.askers, w.asked)
	}
	if c := v.Connectors[0]; c.Reason != capabilities.Active || len(c.Mine) != 1 {
		t.Errorf("connector %+v", c)
	}
	if w.asked[0].Guests {
		t.Error("Ada, a member, asks as if a guest read along")
	}
	// Bob is a guest: his direct conversation is a guest's, whose runs get
	// only what is bound to it (docs/explanation/guests.md), as the view says.
	if _, err := w.service().View(as(w.bob), w.helper, uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	if r := w.asked[1]; !r.Guests || r.PersonID != w.bob {
		t.Errorf("a guest's direct conversation is asked as %+v", r)
	}
}

// A channel's setup is its members' alone: one the caller only reads, or
// does not know, answers as unknown, and an assistant they do not see
// too. In a channel they are a member of, the channel's skills apply and
// their own skills and rules only in a direct conversation, but for their
// always-allow rules, which hold wherever they ask.
func TestAChannelsSetupIsForItsMembers(t *testing.T) {
	t.Parallel()
	w := newWorld()
	s := w.service()
	for _, c := range []uuid.UUID{w.board, uuid.NewV7()} {
		if _, err := s.View(as(w.ada), w.helper, c); !errors.Is(err, assistant.ErrNotFound) {
			t.Errorf("channel %v: %v", c, err)
		}
	}
	if _, err := s.View(as(w.ada), uuid.NewV7(), uuid.UUID{}); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an assistant she does not see: %v", err)
	}
	if len(w.asked) != 0 {
		t.Errorf("a refused view read connectors: %+v", w.asked)
	}
	v, err := s.View(as(w.ada), w.helper, w.general)
	if err != nil {
		t.Fatal(err)
	}
	if skill(v, "release") != capabilities.Active || skill(v, "mine") != capabilities.DirectOnly ||
		rule(v, "Mine") != capabilities.DirectOnly || rule(v, "always: send") != capabilities.Active {
		t.Errorf("skills %+v rules %+v", v.Skills, v.Hooks)
	}
	if r := w.asked[0]; r.ChannelID != w.general || r.PersonID != (uuid.UUID{}) || !r.Guests || w.askers[0] != w.ada {
		t.Errorf("connectors asked for %+v by %v", r, w.askers)
	}
}

// A key reads only what its scopes allow: without skill:read no skills,
// without connector:read no accounts, and a connector whose tools need a
// scope it lacks is not active for it.
func TestAKeySeesWhatItsScopesAllow(t *testing.T) {
	t.Parallel()
	w := newWorld()
	v, err := w.service().View(as(w.ada, identity.ScopeAssistantRead), w.helper, uuid.UUID{})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Skills) != 0 || !slices.Equal(v.Withheld, []string{"skills", "accounts"}) {
		t.Errorf("skills %+v withheld %v", v.Skills, v.Withheld)
	}
	if c := v.Connectors[0]; len(c.Mine) != 0 || c.Reason != capabilities.KeyLacksScope {
		t.Errorf("connector %+v", c)
	}
	all := as(w.ada, identity.ScopeAssistantRead, identity.ScopeSkillRead, identity.ScopeConnectorRead, identity.ScopeDriveRead)
	v, err = w.service().View(all, w.helper, uuid.UUID{})
	if err != nil || len(v.Withheld) != 0 || v.Connectors[0].Reason != capabilities.Active || len(v.Connectors[0].Mine) != 1 {
		t.Errorf("a key with every scope: %+v %v", v, err)
	}
}

// Someone who does not manage a scope sees what its skills and rules do
// to the run, not how they read: no skill that waits for approval, and of
// the organization's rules only their action and tools. An admin sees
// both in full.
func TestOnlyAScopesManagerSeesItsSetupInFull(t *testing.T) {
	t.Parallel()
	w := newWorld()
	v, err := w.service().View(as(w.ada), w.helper, uuid.UUID{})
	if err != nil {
		t.Fatal(err)
	}
	if skill(v, "draft") != "" {
		t.Errorf("a member sees an organization skill that waits for approval: %+v", v.Skills)
	}
	i := slices.IndexFunc(v.Hooks, func(h capabilities.Hook) bool { return h.Scope == hooks.ScopeOrganization })
	h := v.Hooks[i]
	if h.Full || h.Name != "" || h.Pattern != "" || h.ID != (uuid.UUID{}) || h.Action != hooks.ActionDeny || !slices.Equal(h.Tools, []string{"send"}) {
		t.Errorf("a member reads the organization's rule %+v", h)
	}
	if rule(v, "Mine") == "" || !v.Hooks[slices.IndexFunc(v.Hooks, func(h capabilities.Hook) bool { return h.Name == "Mine" })].Full {
		t.Errorf("her own rule is not hers in full: %+v", v.Hooks)
	}
	v, err = w.service().View(asRole(w.ada, identity.RoleAdmin), w.helper, uuid.UUID{})
	if err != nil {
		t.Fatal(err)
	}
	if skill(v, "draft") != capabilities.WaitingForApproval || rule(v, "No sends") != capabilities.Active {
		t.Errorf("an admin's view: skills %+v rules %+v", v.Skills, v.Hooks)
	}
}
