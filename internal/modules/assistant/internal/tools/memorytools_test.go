// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// An action item's owner is a person the roster names for sure: by their
// ref, or by a display name only one person has. A ref the roster does
// not hold for exactly one account (unknown, or shared, which Account
// refuses: people_test.go) sets no owner, and neither does an assistant.
func TestAnOwnerIsAPersonNamedForSure(t *testing.T) {
	ada := identity.Person{ID: uuid.NewV7(), Kind: identity.KindPerson, DisplayName: "Ada"}
	helper := identity.Person{ID: uuid.NewV7(), Kind: identity.KindAssistant, DisplayName: "Helper"}
	r := runs.RosterOf([]identity.Person{ada, helper}, uuid.NewV7())
	if id, err := ownerNamed(r, r.Ref(ada.ID)); err != nil || id != ada.ID {
		t.Errorf("ada's ref: %v, %v", id, err)
	}
	if id, err := ownerNamed(r, " ada "); err != nil || id != ada.ID {
		t.Errorf("ada's name: %v, %v", id, err)
	}
	for _, raw := range []string{"p-0000000000", r.Ref(helper.ID), "Helper"} {
		if id, err := ownerNamed(r, raw); err == nil {
			t.Errorf("%q set owner %v", raw, id)
		}
	}
	twice := runs.RosterOf([]identity.Person{ada, {ID: uuid.NewV7(), Kind: identity.KindPerson, DisplayName: "Ada"}}, uuid.NewV7())
	if id, err := ownerNamed(twice, "Ada"); err == nil {
		t.Errorf("a name two people have set owner %v", id)
	}
}

// Beside a guest (docs/explanation/guests.md) an owner is one of the conversation's
// members: an outsider's ref, id or name, an unknown one and a name two
// members share all get the same answer, so a guest learns nobody from
// them.
func TestBesideAGuestAnOwnerIsAMemberAndTheAnswersTellNothing(t *testing.T) {
	channel := uuid.NewV7()
	ada := identity.Person{ID: uuid.NewV7(), Kind: identity.KindPerson, DisplayName: "Ada"}
	ada2 := identity.Person{ID: uuid.NewV7(), Kind: identity.KindPerson, DisplayName: "Ada"}
	bob := identity.Person{ID: uuid.NewV7(), Kind: identity.KindPerson, DisplayName: "Bob"}
	gus := identity.Person{ID: uuid.NewV7(), Kind: identity.KindPerson, DisplayName: "Gus", Role: identity.RoleGuest}
	everyone := runs.RosterOf([]identity.Person{ada, ada2, bob, gus}, channel)
	r := runs.RosterOf([]identity.Person{ada, ada2, bob, gus}, channel).WithMembers([]chat.Member{{UserID: ada.ID}, {UserID: ada2.ID}, {UserID: gus.ID}})
	if id, err := ownerNamed(r, r.Ref(gus.ID)); err != nil || id != gus.ID {
		t.Errorf("a member: %v, %v", id, err)
	}
	unknown := errNoOwner
	for _, raw := range []string{"Bob", everyone.Ref(bob.ID), bob.ID.String(), "Nobody", "Ada"} {
		if _, err := ownerNamed(r, raw); !errors.Is(err, unknown) {
			t.Errorf("%q answered %v, want the answer for nobody", raw, err)
		}
	}
}
