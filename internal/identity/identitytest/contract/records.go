// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"cmp"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
)

// recordsCases are what a records.Store holds of erased accounts.
var recordsCases = cases{
	{"an erased account's data goes and its assistants become the organization's", erasure},
	{"an erased account is found by no lookup, changed by nothing, and remembered", erasedStaysErased},
	{"the erased accounts are listed a page at a time by id", erasedPaged},
	{"an erased account's own service accounts stay its, disabled, its assistants become the organization's", erasedOwner},
}

func erasure(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := person(t, s, "Ada", 1), person(t, s, "Bob", 2)
	helper, adas := assistant(t, s, "Helper", bob.ID, &bob.ID, 3), assistant(t, s, "Aide", ada.ID, &ada.ID, 3)
	passkey(t, s, bob.ID, "laptop", 4)
	session(t, s, bob.ID, nil, 4)
	apiKey(t, s, bob.ID, 4)
	helperKey := apiKey(t, s, helper.ID, 4)
	if err := s.ChangeProfile(ctx, bob.ID, profileTitle("Engineer"), at(4)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdatePreferences(ctx, bob.ID, people.PreferencesChange{Theme: new("dark")}, at(4)); err != nil {
		t.Fatal(err)
	}
	toBob, toCy := invite(t, s, bob.Email, &ada.ID, 4, 60), invite(t, s, "cy@example.org", &ada.ID, 4, 60)
	p := oidc(t, s, "ID", "https://id.example", "aiyori")
	bobsLink, adasLink := link(t, s, bob.ID, p, "bob", 4), link(t, s, ada.ID, p, "ada", 4)
	if got := must(s.EraseUser(ctx, bob.ID, at(5)))(t); !slices.Equal(got, []uuid.UUID{helper.ID}) {
		t.Errorf("released %v, want %v", got, helper.ID)
	}
	if got := must(s.UserByID(ctx, helper.ID))(t); got.OwnerID != nil || !got.Disabled {
		t.Errorf("the released assistant: %+v", got)
	}
	if got := must(s.UserByID(ctx, adas.ID))(t); got.OwnerID == nil || got.Disabled {
		t.Errorf("another's assistant: %+v", got)
	}
	if got := must(s.APIKeyByID(ctx, helperKey.ID))(t); got.Revoked {
		t.Error("the released assistant's key was revoked")
	}
	if got := must(s.PasskeysOfUser(ctx, bob.ID))(t); len(got) != 0 {
		t.Errorf("passkeys left %+v", got)
	}
	if got := must(s.SessionsOfUser(ctx, bob.ID, at(6), time.Time{}))(t); len(got) != 0 {
		t.Errorf("sessions left %+v", got)
	}
	if got := must(s.APIKeysOfUser(ctx, bob.ID, at(6)))(t); len(got) != 0 {
		t.Errorf("keys left %+v", got)
	}
	_, err := s.ProfileOf(ctx, bob.ID)
	notFound(t, "the erased account's profile", err)
	_, err = s.PreferencesOf(ctx, bob.ID)
	notFound(t, "the erased account's preferences", err)
	_, err = s.SignOnLinkBySubject(ctx, p.ID, bobsLink.Subject)
	notFound(t, "the erased account's sign-on link", err)
	if got := must(s.SignOnLinkBySubject(ctx, p.ID, adasLink.Subject))(t); got.ID != adasLink.ID {
		t.Errorf("another's link %v", got.ID)
	}
	_, err = s.InviteByID(ctx, toBob.ID)
	notFound(t, "the invitation to the erased address", err)
	if _, err := s.InviteByID(ctx, toCy.ID); err != nil {
		t.Errorf("another address's invitation: %v", err)
	}
}

func erasedStaysErased(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := person(t, s, "Ada", 1), person(t, s, "Bob", 2)
	if _, err := s.EraseUser(ctx, bob.ID, at(3)); err != nil {
		t.Fatal(err)
	}
	_, err := s.UserByID(ctx, bob.ID)
	notFound(t, "the erased account by id", err)
	_, err = s.UserByEmail(ctx, bob.Email)
	notFound(t, "the erased account by address", err)
	_, err = s.UserByHandle(ctx, bob.Handle)
	notFound(t, "the erased account by handle", err)
	if got := ids(must(s.ListUsers(ctx))(t)); !slices.Equal(got, []uuid.UUID{ada.ID}) {
		t.Errorf("listed %v, want ada alone", got)
	}
	if got := must(s.UsersByIDs(ctx, []uuid.UUID{bob.ID}))(t); len(got) != 0 {
		t.Errorf("by ids %+v", got)
	}
	notFound(t, "the erased account enabled", s.SetUserDisabled(ctx, bob.ID, nil))
	notFound(t, "the erased account promoted", s.SetUserRole(ctx, bob.ID, identity.RoleAdmin))
	if !must(s.Erased(ctx, bob.ID))(t) || must(s.Erased(ctx, ada.ID))(t) {
		t.Error("erased: bob not, or ada")
	}
	if got := must(s.ErasedIDs(ctx))(t); !slices.Equal(got, []uuid.UUID{bob.ID}) {
		t.Errorf("erased ids %v", got)
	}
	_, err = s.EraseUser(ctx, bob.ID, at(4))
	notFound(t, "an account erased twice", err)
	_, err = s.EraseUser(ctx, assistant(t, s, "Bot", ada.ID, nil, 5).ID, at(5))
	notFound(t, "an assistant erased", err)
	// The address is free for a new account.
	again := newPerson("Bob", 6)
	insert(t, s, again)
	if got := must(s.UserByEmail(ctx, bob.Email))(t); got.ID != again.ID {
		t.Errorf("the address names %v, want the new %v", got.ID, again.ID)
	}
}

func erasedOwner(t *testing.T, s Store) {
	ctx := t.Context()
	bob := person(t, s, "Bob", 1)
	helper, grok := assistant(t, s, "Helper", bob.ID, &bob.ID, 2), ownServiceAccount(t, s, "Grok", bob.ID, 2)
	released := must(s.EraseUser(ctx, bob.ID, at(3)))(t)
	want := []uuid.UUID{helper.ID, grok.ID}
	if !sameIDs(released, want) {
		t.Errorf("released %v, want %v", released, want)
	}
	got := must(s.UserByID(ctx, helper.ID))(t)
	if got.OwnerID != nil || !got.Disabled {
		t.Errorf("the erased person's assistant: %+v", got)
	}
	got = must(s.UserByID(ctx, grok.ID))(t)
	if got.OwnerID == nil || *got.OwnerID != bob.ID || !got.Disabled {
		t.Errorf("the erased person's service account: %+v", got)
	}
}

// sameIDs reports whether got holds want's ids in any order: a statement's
// RETURNING promises none.
func sameIDs(got, want []uuid.UUID) bool {
	byString := func(a, b uuid.UUID) int { return cmp.Compare(a.String(), b.String()) }
	got, want = slices.Clone(got), slices.Clone(want)
	slices.SortFunc(got, byString)
	slices.SortFunc(want, byString)
	return slices.Equal(got, want)
}

// erasedPaged: three erased accounts and a living person; read with a
// limit of one, each page holds at most one id, and the pages together are
// the erased accounts in the order of their ids.
func erasedPaged(t *testing.T, s Store) {
	ctx := t.Context()
	person(t, s, "Ada", 1)
	var want []uuid.UUID
	for i, name := range []string{"Bob", "Cy", "Dee"} {
		u := person(t, s, name, 2+i)
		if _, err := s.EraseUser(ctx, u.ID, at(10+i)); err != nil {
			t.Fatal(err)
		}
		want = append(want, u.ID)
	}
	slices.SortFunc(want, uuid.UUID.Compare)

	var got []uuid.UUID
	for after := (uuid.UUID{}); len(got) <= len(want); {
		page := must(s.ErasedIDsAfter(ctx, after, 1))(t)
		if len(page) > 1 {
			t.Fatalf("a page of limit 1 holds %v", page)
		}
		if len(page) == 0 {
			break
		}
		got = append(got, page...)
		after = page[0]
	}
	if !slices.Equal(got, want) {
		t.Errorf("erased ids page by page %v, want %v", got, want)
	}
}
