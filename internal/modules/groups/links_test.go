// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package groups_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/grouplinks"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/claims"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/groupstest"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// linkedWorld is chat on its fakes with the groups module as its groups,
// and a private channel of Ada's linked to her group @ops, which Bob is
// in: she linked it as the group's manager.
type linkedWorld struct {
	chat     *chattest.Stack
	links    *grouplinks.Service
	store    *groupstest.Store
	people   *groupstest.People
	service  *groups.Service
	claims   *claims.Service
	ada      context.Context
	adaID    uuid.UUID
	bobID    uuid.UUID
	admin    context.Context
	channel  uuid.UUID
	ops      groups.Group
	provider uuid.UUID
}

func newLinkedWorld(t *testing.T) *linkedWorld {
	w := &linkedWorld{chat: chattest.NewStack(t), store: groupstest.NewStore(), provider: uuid.NewV7()}
	w.links = grouplinks.New(w.chat.Service, w.chat.Store)
	w.ada, w.adaID = w.chat.Member()
	_, w.bobID = w.chat.Member()
	var adminID uuid.UUID
	w.admin, adminID = w.chat.Person(identity.RoleAdmin)
	w.people = &groupstest.People{}
	w.people.Enable(w.adaID, w.bobID, adminID)
	w.service = groups.NewService(groups.Ports{Store: w.store, People: w.people, Workspace: &workspace{who: identity.WhoEveryone}, Channels: w.links,
		Providers: providers{names: map[uuid.UUID]string{w.provider: "Okta"}}, Now: func() time.Time { return w.chat.Now }})
	w.claims = claims.New(w.service)
	w.chat.Service.SetGroups(w.service)
	var err error
	if w.ops, err = w.service.Create(w.ada, groups.New{Handle: "ops", DisplayName: "Ops", Members: []uuid.UUID{w.bobID}}); err != nil {
		t.Fatal(err)
	}
	w.channel = w.chat.Channel(w.ada, "ops", chat.KindPrivate).ID
	if _, err := w.links.Link(w.ada, w.channel, w.ops.ID, false); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(w.members(t), w.bobID) {
		t.Fatal("Bob joins through the link")
	}
	return w
}

func (w *linkedWorld) members(t *testing.T) []uuid.UUID {
	t.Helper()
	ms, err := w.chat.Service.Members(w.ada, w.channel)
	if err != nil {
		t.Fatal(err)
	}
	var out []uuid.UUID
	for _, m := range ms {
		out = append(out, m.UserID)
	}
	return out
}

// revoked checks that the link went with the right: Bob, who came only
// through it, left, Ada was told, and the audit names the reason.
func (w *linkedWorld) revoked(t *testing.T) {
	t.Helper()
	if links, err := w.links.Links(w.ada, w.channel); err != nil || len(links) != 0 {
		t.Fatalf("links %v, %v: the right went", links, err)
	}
	if slices.Contains(w.members(t), w.bobID) {
		t.Error("Bob came only through the link and stays")
	}
	told := false
	for _, m := range w.chat.Store.Notices() {
		if r, ok := m.(notify.Request); ok && len(r.Recipients) == 1 && r.Recipients[0].UserID == w.adaID && r.Recipients[0].Source == grouplinks.SourceUnlinked {
			told = true
		}
	}
	if !told {
		t.Error("Ada was not told")
	}
	if e := w.chat.Audit.Entries(); !slices.ContainsFunc(e, func(e audit.Entry) bool {
		return e.Action == audit.ChannelGroupUnlinked && e.Details["reason"] == "right_lost"
	}) {
		t.Errorf("audit %+v", e)
	}
}

// A claim takes the group over: the link Ada made as its manager goes as
// the module hears the group's change.
func TestAClaimTakesTheRightALinkWasMadeUnder(t *testing.T) {
	w := newLinkedWorld(t)
	if _, err := w.claims.SetClaim(w.admin, w.ops.ID, &w.provider, "ops-team"); err != nil {
		t.Fatal(err)
	}
	if err := w.service.Recheck(context.Background(), w.ops.ID); err != nil { // heard: group.updated
		t.Fatal(err)
	}
	w.revoked(t)
}

// A group SCIM manages gives no manager's right: the same. No change
// hands a group to SCIM, so its row is stored anew as the provider's.
func TestSCIMTakesTheRightALinkWasMadeUnder(t *testing.T) {
	w := newLinkedWorld(t)
	err := w.store.InTx(context.Background(), func(ctx context.Context, tx groups.Store) error {
		g, err := tx.ForUpdate(ctx, w.ops.ID)
		if err != nil {
			return err
		}
		if err := tx.Delete(ctx, g.ID); err != nil {
			return err
		}
		g.ManagedBy, g.ExternalID = &w.provider, "00g1"
		return tx.Insert(ctx, g)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.service.Recheck(context.Background(), w.ops.ID); err != nil { // heard: group.updated
		t.Fatal(err)
	}
	w.revoked(t)
}

// A link whose right holds stays, however often it is checked.
func TestARightThatHoldsKeepsItsLink(t *testing.T) {
	w := newLinkedWorld(t)
	for range 2 {
		if err := w.service.Recheck(context.Background(), w.ops.ID); err != nil {
			t.Fatal(err)
		}
		if err := w.service.RecheckLinker(context.Background(), w.adaID, uuid.UUID{}); err != nil {
			t.Fatal(err)
		}
	}
	if links, _ := w.links.Links(w.ada, w.channel); len(links) != 1 {
		t.Fatalf("links %v: the right holds", links)
	}
}

// Ada's account is disabled: the links she made as a manager go as the
// module hears it (account.disabled).
func TestADisabledManagersLinksGo(t *testing.T) {
	w := newLinkedWorld(t)
	w.people.Disable(w.adaID)
	if err := w.service.RecheckLinker(context.Background(), w.adaID, uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	w.revoked(t)
}

// An admin does not enter Ada's private channel by adding themselves to
// her group linked to it; only Ada changes its members while it is
// linked, and the admin may still delete it.
func TestOnlyTheCreatorChangesTheMembersOfAGroupLinkedToAPrivateChannel(t *testing.T) {
	w := newLinkedWorld(t)
	p, err := identity.PrincipalFrom(w.admin)
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.service.AddMember(w.admin, w.ops.ID, p.UserID)
	if !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("the admin adds themselves: %v", err)
	}
	_, err = w.service.RemoveMember(w.admin, w.ops.ID, w.bobID)
	if !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("the admin removes Bob: %v", err)
	}
	if err := w.service.Delete(w.admin, w.ops.ID); err != nil {
		t.Fatalf("the admin deletes the group: %v", err)
	}
}
