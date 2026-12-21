// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package people_test

import (
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
)

// userNames pages through the accounts q asks for, two at a time.
func userNames(t *testing.T, h *harness, ctx context.Context, q people.UserQuery) []string {
	t.Helper()
	var out []string
	q.Limit = 2
	for range 10 {
		page, err := h.People.Users(ctx, q)
		if err != nil {
			t.Fatalf("users %+v: %v", q, err)
		}
		for _, u := range page.Items {
			out = append(out, u.DisplayName)
		}
		if page.Next == "" {
			return out
		}
		q.Cursor = page.Next
	}
	t.Fatalf("more than 10 pages for %+v", q)
	return nil
}

func (h *harness) account(kind identity.Kind, name, email string) identity.User {
	h.T.Helper()
	u := identity.User{ID: uuid.NewV7(), Kind: kind, DisplayName: name, Email: email, Role: identity.RoleMember, CreatedAt: h.Now}
	if err := h.Store.InsertUser(context.Background(), u); err != nil {
		h.T.Fatal(err)
	}
	return u
}

func TestUsersSearchedSortedAndPaged(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	h.account(identity.KindPerson, "Carla Reyes", "carla@example.org")
	h.account(identity.KindPerson, "Bob", "bob@example.org")
	h.account(identity.KindPerson, "Devika Rao", "dev@ops.example.org")
	h.account(identity.KindService, "Deploy bot", "")

	all := userNames(t, h, admin, people.UserQuery{})
	if !slices.IsSorted(all) || len(all) != 5 {
		t.Errorf("all accounts: %v, want 5 by name", all)
	}
	for _, c := range []struct {
		q    people.UserQuery
		want []string
	}{
		{people.UserQuery{Text: " RE "}, []string{"Carla Reyes"}},
		{people.UserQuery{Text: "ops.example"}, []string{"Devika Rao"}},
		{people.UserQuery{Text: "de"}, []string{"Deploy bot", "Devika Rao"}},
		{people.UserQuery{Kinds: []identity.Kind{identity.KindService}}, []string{"Deploy bot"}},
		{people.UserQuery{Text: "%"}, nil},
		{people.UserQuery{Text: "de", Kinds: []identity.Kind{identity.KindPerson}}, []string{"Devika Rao"}},
	} {
		if got := userNames(t, h, admin, c.q); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.q, got, c.want)
		}
	}
}

// A cursor carries a key and names no account, so an account's id is no
// cursor; a malformed one, a wrong kind, a long text or text PostgreSQL
// refuses (not UTF-8, NUL) is refused.
func TestUsersRefuseABadQuery(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	bob := h.account(identity.KindPerson, "Bob", "bob@example.org")
	for _, q := range []people.UserQuery{
		{Cursor: bob.ID.String()}, {Cursor: "!!"}, {Cursor: "c2hvcnQ"},
		{Kinds: []identity.Kind{"robot"}}, {Text: strings.Repeat("a", 101)}, {Text: "bo\xffb"}, {Text: "bo\x00b"},
		{Cursor: base64.RawURLEncoding.EncodeToString([]byte(bob.ID.String() + "Bo\xffb"))},
		{Cursor: base64.RawURLEncoding.EncodeToString([]byte(bob.ID.String() + "Bo\x00b"))},
	} {
		if _, err := h.People.Users(admin, q); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%+v: %v, want identity.ErrInvalidInput", q, err)
		}
	}
}

// One account by id, as Users lists it: only admins may, and an id no
// account has is not found.
func TestOneUserByIDIsAnAdminsOnly(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	bot := h.account(identity.KindService, "Deploy bot", "")
	got, err := h.People.User(h.As(ada.Token), bot.ID)
	if err != nil || got.ID != bot.ID || got.Kind != identity.KindService {
		t.Errorf("an admin: %+v, %v", got, err)
	}
	if _, err := h.People.User(h.As(ada.Token), uuid.NewV7()); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("no such account: %v", err)
	}
	invite, _ := h.Invitations.Invite(h.As(ada.Token), "bob@example.org", identity.RoleMember)
	bob, _ := h.Register(invite.Link, "Bob")
	if _, err := h.People.User(h.As(bob.Token), bot.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
}
