// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sessions_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
)

func TestPeopleSeeAndEndTheirSessions(t *testing.T) {
	h := identitytest.NewStack(t)
	invite, _ := h.Invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	laptop, credentialID := h.Register(invite.Link, "Bob")
	phone, err := h.Login(credentialID, laptop.User.Handle)
	if err != nil {
		t.Fatal(err)
	}

	views, err := sessions.New(h.Service, h.Store).Sessions(h.As(phone.Token))
	if err != nil || len(views) != 2 {
		t.Fatalf("sessions %v, %v; want 2", views, err)
	}
	var laptopView sessions.SessionView
	for _, v := range views {
		if !v.Current {
			laptopView = v
		}
	}
	if laptopView.UserAgent != "Firefox" {
		t.Errorf("the other session is %+v, want the Firefox one", laptopView)
	}
	if err := sessions.New(h.Service, h.Store).RevokeSession(h.As(phone.Token), laptopView.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Service.Authenticate(context.Background(), laptop.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("revoked laptop: %v", err)
	}
	if err := sessions.New(h.Service, h.Store).Logout(h.As(phone.Token)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Service.Authenticate(context.Background(), phone.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("after logout: %v", err)
	}
}

func TestNobodyEndsAnotherPersonsSession(t *testing.T) {
	h := identitytest.NewStack(t)
	admin := h.Admin()
	invite, _ := h.Invitations.Invite(h.As(admin.Token), "bob@example.org", identity.RoleMember)
	bob, _ := h.Register(invite.Link, "Bob")
	adminSessions, _ := sessions.New(h.Service, h.Store).Sessions(h.As(admin.Token))

	if err := sessions.New(h.Service, h.Store).RevokeSession(h.As(bob.Token), adminSessions[0].ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("bob revokes the admin's session: %v, want ErrNotFound", err)
	}
	if _, err := h.Accounts.DisableUser(h.As(bob.Token), admin.User.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("member signs out the admin: %v, want ErrForbidden", err)
	}
	if _, err := h.Accounts.DisableUser(h.As(admin.Token), bob.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Service.Authenticate(context.Background(), bob.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("bob after the admin disabled the account: %v", err)
	}
}

func TestSignOutEverywhere(t *testing.T) {
	h := identitytest.NewStack(t)
	invite, _ := h.Invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	laptop, credentialID := h.Register(invite.Link, "Bob")
	phone, _ := h.Login(credentialID, laptop.User.Handle)

	if err := sessions.New(h.Service, h.Store).RevokeAllSessions(h.As(phone.Token)); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{laptop.Token, phone.Token} {
		if _, err := h.Service.Authenticate(context.Background(), token); !errors.Is(err, identity.ErrUnauthenticated) {
			t.Errorf("a session survived: %v", err)
		}
	}
}

// A session idle for too long signs in no more, so the device list leaves
// it out like a revoked one.
func TestTheDeviceListLeavesOutIdleSessions(t *testing.T) {
	h := identitytest.NewStack(t)
	invite, _ := h.Invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	laptop, credentialID := h.Register(invite.Link, "Bob")
	h.Now = h.Now.Add(h.Service.Kernel().Settings().IdleTimeout)
	phone, _ := h.Login(credentialID, laptop.User.Handle)
	if _, err := h.Service.Authenticate(context.Background(), laptop.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("the idle laptop: %v, want ErrUnauthenticated", err)
	}

	listed, err := sessions.New(h.Service, h.Store).Sessions(h.As(phone.Token))
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].ID != phone.SessionID {
		t.Errorf("listed %+v, want the phone alone", listed)
	}
}

// Every way of signing in starts its session here with the account it
// read before: one disabled or deleted since gets none.
func TestNoSessionStartsForAnAccountThatEnded(t *testing.T) {
	h := identitytest.NewStack(t)
	bob, ctx := h.Member(), context.Background()
	at := h.Now
	if err := h.Store.SetUserDisabled(ctx, bob.User.ID, &at); err != nil {
		t.Fatal(err)
	}
	for _, user := range []identity.User{bob.User, {ID: uuid.New()}} {
		_, err := sessions.Start(ctx, h.Service.Kernel(), h.Store, user, identity.Session{}, identity.Principal{})
		if !errors.Is(err, sessions.ErrAccountEnded) {
			t.Errorf("account %v: %v, want ErrAccountEnded", user.ID, err)
		}
	}
}
