// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/templatestest"
)

const guest = "eve@client.example"

// project is the request of the template project-channel for the client
// acme, with the member and the guest eve.
func (w *world) project() applying.Request {
	return applying.Request{
		TemplateID: "project-channel", Version: 1,
		Values: map[string]any{
			"project": "acme", "team": []any{w.member.String(), w.owner.String()}, "topics": []any{"Customer"}, "guests": []any{guest, "Eve@client.example"},
		},
		Assistant: applying.Choice{Owner: assistant.OwnerMe, Provider: "anthropic", Model: "claude-sonnet-5-5"},
	}
}

// stored is all the store has of the applied template id, as text.
func (w *world) stored(id uuid.UUID) (applying.Applied, string) {
	w.t.Helper()
	a, err := w.store.Applied(w.t.Context(), id)
	if err != nil {
		w.t.Fatal(err)
	}
	raw, err := json.Marshal(a)
	if err != nil {
		w.t.Fatal(err)
	}
	return a, string(raw)
}

// The channel is created first, with its members and labels, and the
// other parts in it. Nobody is invited yet, and what is stored has no
// address.
func TestTheChannelComesFirstAndTheOtherPartsGoIntoIt(t *testing.T) {
	w := newWorldOf(t, templatestest.Project)
	a := w.apply(w.as(w.admin), w.project())
	if len(a.Parts) != 4 || a.Parts[0].Kind != definition.KindChannel || a.Parts[2].Kind != definition.KindMembership {
		t.Fatalf("parts %+v", a.Parts)
	}
	room := a.Parts[0].ID
	if role, _ := w.channels.role(room, w.admin); role != chat.RoleOwner {
		t.Errorf("the applier's role %q", role)
	}
	for _, id := range []uuid.UUID{w.member, w.owner, a.Parts[1].ID} {
		if _, in := w.channels.role(room, id); !in {
			t.Errorf("%s is not in the channel", id)
		}
	}
	if a.Parts[2].ID != room || w.flows.created[0].ChannelID != room || !slices.Equal(w.labels.put[room], []uuid.UUID{w.labels.customer}) {
		t.Errorf("membership in %s, workflow in %s, labels %v; want %s", a.Parts[2].ID, w.flows.created[0].ChannelID, w.labels.put, room)
	}
	if !slices.Equal(a.Uninvited[2], []string{guest}) || len(w.invites.rows) != 0 {
		t.Errorf("uninvited %v, invited %v", a.Uninvited, w.invites.rows)
	}
	if _, raw := w.stored(a.ID); strings.Contains(strings.ToLower(raw), "client.example") {
		t.Errorf("stored %s", raw)
	}
}

// An admin's browser session invites the guests last, to the channel the
// part created alone; the applied template keeps the invitations' ids.
func TestAnAdminsSessionInvitesTheGuests(t *testing.T) {
	w := newWorldOf(t, templatestest.Project)
	a := w.apply(w.as(w.admin), w.project())
	results, err := w.s.InviteGuests(w.as(w.admin), a.ID, a.Uninvited)
	if err != nil || len(results) != 1 || results[0].Issued.Link == "" {
		t.Fatalf("invited %+v, %v", results, err)
	}
	rows := w.invites.rows
	if len(rows) != 1 || rows[0].Email != guest || rows[0].Role != identity.RoleGuest || !slices.Equal(rows[0].Guest.ChannelIDs, []uuid.UUID{a.Parts[0].ID}) {
		t.Errorf("invited %+v", rows)
	}
	got, raw := w.stored(a.ID)
	if !slices.Equal(got.Parts[0].Invitations, w.invites.issued) || strings.Contains(raw, "client.example") || strings.Contains(raw, "invite#") {
		t.Errorf("stored %s", raw)
	}
	before := len(w.invites.rows)
	for _, part := range []int{0, 9} {
		if _, err := w.s.InviteGuests(w.as(w.admin), a.ID, map[int][]string{2: {guest}, part: {guest}}); !errors.Is(err, templates.ErrNotFound) {
			t.Errorf("part %d, which created no channel: %v", part, err)
		}
	}
	if len(w.invites.rows) != before {
		t.Errorf("invited %+v", w.invites.rows[before:])
	}
}

// twoChannels stores a template applied with two channel parts.
func (w *world) twoChannels() applying.Applied {
	w.t.Helper()
	a := applying.Applied{ID: uuid.NewV7(), TemplateID: "two", Version: 1, AppliedBy: w.admin, OwnerID: w.admin, Parts: []applying.AppliedPart{
		{Index: 0, Kind: definition.KindChannel, ID: uuid.NewV7(), Created: true},
		{Index: 1, Kind: definition.KindChannel, ID: uuid.NewV7(), Created: true},
	}}
	if err := w.store.Insert(w.t.Context(), a, templates.AppliedEvent{AppliedID: a.ID, OwnerID: w.admin}); err != nil {
		w.t.Fatal(err)
	}
	return a
}

// A guest of two channels gets one invitation for both, as a second would
// revoke the first; each channel's part keeps its id.
func TestAGuestOfTwoChannelsGetsOneInvitation(t *testing.T) {
	w := newWorldOf(t, templatestest.Project)
	a := w.twoChannels()
	one, two := a.Parts[0].ID, a.Parts[1].ID
	results, err := w.s.InviteGuests(w.as(w.admin), a.ID, map[int][]string{0: {guest}, 1: {"bob@client.example", " Eve@client.example"}})
	if err != nil || len(results) != 2 {
		t.Fatalf("invited %+v, %v", results, err)
	}
	rows := w.invites.rows
	if len(rows) != 2 || !slices.Equal(rows[0].Guest.ChannelIDs, []uuid.UUID{one, two}) || !slices.Equal(rows[1].Guest.ChannelIDs, []uuid.UUID{two}) {
		t.Errorf("rows %+v", rows)
	}
	got, _ := w.stored(a.ID)
	if !slices.Equal(got.Parts[0].Invitations, w.invites.issued[:1]) || !slices.Equal(got.Parts[1].Invitations, w.invites.issued) {
		t.Errorf("stored %+v, issued %v", got.Parts, w.invites.issued)
	}
}

// More guests than one call to identity takes: when the second call
// fails, the links of the first are answered and their ids kept.
func TestALaterFailureKeepsTheInvitationsIssued(t *testing.T) {
	w := newWorldOf(t, templatestest.Project)
	a := w.twoChannels()
	w.invites.most = invitations.MaxInvites
	many := make([]string, invitations.MaxInvites+1)
	for i := range many {
		many[i] = strconv.Itoa(i) + "@client.example"
	}
	results, err := w.s.InviteGuests(w.as(w.admin), a.ID, map[int][]string{0: many})
	if err != nil || len(results) != len(many) {
		t.Fatalf("%d results, %v", len(results), err)
	}
	if results[0].Issued.Link == "" || !errors.Is(results[len(many)-1].Err, errInvites) || results[len(many)-1].Email != many[len(many)-1] {
		t.Errorf("first %+v, last %+v", results[0], results[len(many)-1])
	}
	if got, _ := w.stored(a.ID); len(got.Parts[0].Invitations) != invitations.MaxInvites {
		t.Errorf("kept %d ids", len(got.Parts[0].Invitations))
	}
}

// Applied by a member or with an API key, an admin's with every scope
// too, the channel is created, nobody can be invited, and the preview and
// the answer list the addresses for an admin.
func TestNobodyElseInvitesTheGuests(t *testing.T) {
	w := newWorldOf(t, templatestest.Project)
	scopes := []string{identity.ScopeAssistantWrite, identity.ScopeChatWrite, identity.ScopeWorkflowWrite}
	admins := slices.Clone(scopes)
	for _, s := range scopes {
		admins = append(admins, identity.AdminScope(s))
	}
	key := func(role identity.Role, id uuid.UUID, scopes []string) context.Context {
		return identity.WithPrincipal(t.Context(), identity.Principal{UserID: id, Role: role, KeyID: uuid.NewV7(), Scopes: scopes})
	}
	for name, ctx := range map[string]context.Context{
		"a member's session": w.as(w.member),
		"a member's key":     key(identity.RoleMember, w.member, scopes),
		"an admin's key":     key(identity.RoleAdmin, w.admin, admins),
	} {
		r := w.project()
		r.Values["project"] = strings.ReplaceAll(strings.ReplaceAll(name, " ", "-"), "'", "")
		p, err := w.s.Preview(ctx, r)
		if err != nil || !p.Applicable() {
			t.Fatalf("%s: preview %+v, %v", name, p, err)
		}
		if c := p.Parts[0].Channel; c.Invites || !slices.Equal(c.Guests, []string{guest}) {
			t.Errorf("%s: previewed %+v", name, c)
		}
		a := w.apply(ctx, r)
		if !slices.Equal(a.Uninvited[2], []string{guest}) {
			t.Errorf("%s: answer %+v", name, a.Uninvited)
		}
		if _, err := w.s.InviteGuests(ctx, a.ID, a.Uninvited); !errors.Is(err, identity.ErrForbidden) {
			t.Errorf("%s: invites: %v", name, err)
		}
		if _, raw := w.stored(a.ID); strings.Contains(raw, "client.example") {
			t.Errorf("%s: stored %s", name, raw)
		}
	}
	if len(w.invites.rows) != 0 {
		t.Errorf("invited %+v", w.invites.rows)
	}
}

// A part that fails after the channel, and a store that fails after every
// part, take the channel back and send no invitation.
func TestAFailureUndoesTheChannelAndInvitesNobody(t *testing.T) {
	for name, fail := range map[string]func(*world){
		"a later part": func(w *world) { w.flows.fails = errBroken },
		"a label":      func(w *world) { w.labels.fails = errBroken },
		"the store":    func(w *world) { w.store.Fails = errBroken },
	} {
		w := newWorldOf(t, templatestest.Project)
		fail(w)
		_, err := w.s.Apply(w.as(w.admin), w.project())
		if !errors.Is(err, errBroken) {
			t.Errorf("%s: %v", name, err)
		}
		if len(w.channels.made) != 1 || !slices.Equal(w.channels.discarded, w.channels.made) || len(w.invites.rows) != 0 || w.store.Len() != 0 {
			t.Errorf("%s: made %v, discarded %v, invited %v, stored %d", name, w.channels.made, w.channels.discarded, w.invites.rows, w.store.Len())
		}
	}
}

// An address that cannot be invited is that row's outcome, and leaves the
// template applied and without an invitation.
func TestARefusedInvitationLeavesTheTemplateApplied(t *testing.T) {
	w := newWorldOf(t, templatestest.Project)
	w.invites.refuses = identity.ErrConflict
	a := w.apply(w.as(w.admin), w.project())
	results, err := w.s.InviteGuests(w.as(w.admin), a.ID, a.Uninvited)
	if err != nil || len(results) != 1 || !errors.Is(results[0].Err, identity.ErrConflict) {
		t.Errorf("refused: %+v, %v", results, err)
	}
	if got, _ := w.stored(a.ID); len(got.Parts[0].Invitations) != 0 || len(w.channels.discarded) != 0 {
		t.Errorf("stored %+v, discarded %v", got.Parts, w.channels.discarded)
	}
}

// The preview names the channel, its members and each invitation, and
// the parts in it by the channel part; it writes nothing.
func TestThePreviewListsTheNewChannel(t *testing.T) {
	w := newWorldOf(t, templatestest.Project)
	p, err := w.s.Preview(w.as(w.admin), w.project())
	if err != nil || !p.Applicable() || len(p.Parts) != 4 {
		t.Fatalf("preview %+v, %v", p, err)
	}
	c := p.Parts[0].Channel
	if c.Name != "acme" || c.Kind != chat.KindPrivate || c.Topic != "The project acme" || !slices.Equal(c.Labels, []string{"customer"}) ||
		!slices.Equal(c.Members, []uuid.UUID{w.member, w.owner}) || !slices.Equal(c.Guests, []string{guest}) || !c.Invites {
		t.Errorf("channel %+v", c)
	}
	for _, i := range []int{2, 3} {
		if at := p.Parts[i].ChannelPart; at == nil || *at != 2 || p.Parts[i].ChannelID != (uuid.UUID{}) {
			t.Errorf("part %d is in %v, %v", i, at, p.Parts[i].ChannelID)
		}
	}
	if len(w.channels.made) != 0 || len(w.invites.rows) != 0 {
		t.Errorf("made %v, invited %v", w.channels.made, w.invites.rows)
	}
}

// What createChannel, addChannelMember and a label's name would refuse,
// the preview refuses, and applying creates nothing.
func TestAChannelPartIsRefusedAsItsOperationsWould(t *testing.T) {
	for name, c := range map[string]struct {
		ctx    func(*world) context.Context
		change func(*world, applying.Request)
		code   applying.RefusalCode
	}{
		"a key without chat:write": {func(w *world) context.Context { return w.withKey(w.member, identity.ScopeAssistantWrite) }, nil, applying.RefusedForbidden},
		"a taken name":             {nil, func(w *world, _ applying.Request) { w.channels.names = map[string]bool{"acme": true} }, applying.RefusedConflict},
		"a name no channel has":    {nil, func(_ *world, r applying.Request) { r.Values["project"] = "Two words" }, applying.RefusedInvalid},
		"an unknown member":        {nil, func(_ *world, r applying.Request) { r.Values["team"] = []any{uuid.NewV7().String()} }, applying.RefusedNotFound},
		"an unknown label":         {nil, func(_ *world, r applying.Request) { r.Values["topics"] = []any{"none"} }, applying.RefusedNotFound},
	} {
		w := newWorldOf(t, templatestest.Project)
		ctx, r := w.as(w.member), w.project()
		if c.ctx != nil {
			ctx = c.ctx(w)
		}
		if c.change != nil {
			c.change(w, r)
		}
		p, err := w.s.Preview(ctx, r)
		if err != nil || len(p.Parts) == 0 || p.Parts[0].Refusal == nil || p.Parts[0].Refusal.Code != c.code {
			t.Errorf("%s: preview %+v, %v", name, p, err)
			continue
		}
		if name == "an unknown label" && (len(p.Parts[0].Refusal.Problems) != 1 || p.Parts[0].Refusal.Problems[0].Code != definition.CodeUnknownLabel) {
			t.Errorf("%s: %+v", name, p.Parts[0].Refusal)
		}
		var part *templates.PartError
		if _, err := w.s.Apply(ctx, r); !errors.As(err, &part) || part.Created || len(w.channels.made) != 0 {
			t.Errorf("%s: applied %v, made %v", name, err, w.channels.made)
		}
	}
}

// The channel stays unless removing is asked to archive it.
func TestRemovingArchivesTheChannelOnlyWhenAsked(t *testing.T) {
	w := newWorldOf(t, templatestest.Project)
	a := w.apply(w.as(w.admin), w.project())
	parts, err := w.s.Remove(w.as(w.admin), a.ID, applying.Removal{})
	if err != nil || outcomes(parts)["channel"] != applying.Kept || len(w.channels.archived) != 0 {
		t.Errorf("removed %+v, %v; archived %v", parts, err, w.channels.archived)
	}
	r := w.project()
	r.Values["project"] = "other"
	a = w.apply(w.as(w.admin), r)
	parts, err = w.s.Remove(w.as(w.admin), a.ID, applying.Removal{ArchiveChannels: true})
	if err != nil || outcomes(parts)["channel"] != applying.Archived || !slices.Equal(w.channels.archived, []uuid.UUID{a.Parts[0].ID}) {
		t.Errorf("removed %+v, %v; archived %v", parts, err, w.channels.archived)
	}
}

// One who may not archive the channel any more is refused, and the
// applied template stays.
func TestArchivingNeedsTheChannelsRight(t *testing.T) {
	w := newWorldOf(t, templatestest.Project)
	a := w.apply(w.as(w.member), w.project())
	w.channels.members[a.Parts[0].ID][w.member] = chat.RoleMember
	_, err := w.s.Remove(w.as(w.member), a.ID, applying.Removal{ArchiveChannels: true})
	var part *templates.PartError
	if !errors.As(err, &part) || part.Kind != definition.KindChannel || !errors.Is(err, chat.ErrForbidden) || w.store.Len() != 1 {
		t.Errorf("removed: %v, stored %d", err, w.store.Len())
	}
}
