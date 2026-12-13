// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectorstest

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

func connections(t *testing.T, s connectors.Store, w Written) {
	ctx := t.Context()
	srv := addServer(t, s, "drive")
	ada, bob := uuid.NewV7(), uuid.NewV7()
	first := newConnection(srv.ID, connectors.SidePerson, ada, "", at.Add(time.Minute))
	first.Version, first.RefreshedAt, first.Accesses = 7, &at, []string{"calendar"}
	if id := save(t, s, first); id != first.ID {
		t.Errorf("a new connection is stored under its id: %v", id)
	}
	if got, err := s.Connection(ctx, first.ID); err != nil || got.Version != 1 || got.RefreshedAt != nil || !sameConnection(got, first) {
		t.Errorf("a new connection, version 1, not refreshed: %+v, %v", got, err)
	}
	again := savedAgain(t, s, first)
	other := newConnection(srv.ID, connectors.SidePerson, ada, "ada@work.example", at)
	org := newConnection(srv.ID, connectors.SideOrganization, uuid.UUID{}, "", at.Add(2*time.Minute))
	bobs := newConnection(srv.ID, connectors.SidePerson, bob, "", at)
	for _, c := range []connectors.Connection{other, org, bobs} {
		save(t, s, c)
	}
	if got, err := s.ConnectionOf(ctx, srv.ID, connectors.SideOrganization, uuid.UUID{}, ""); err != nil || got.ID != org.ID {
		t.Errorf("the organization's: %+v, %v", got, err)
	}
	if got, err := s.ConnectionOf(ctx, srv.ID, connectors.SidePerson, ada, "ada@work.example"); err != nil || got.ID != other.ID {
		t.Errorf("ada's other account: %+v, %v", got, err)
	}
	if _, err := s.ConnectionOf(ctx, srv.ID, connectors.SideChannel, ada, ""); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("a side without one: %v", err)
	}
	connected(t, s, []uuid.UUID{other.ID, bobs.ID, first.ID}, connectors.SidePerson, nil)
	connected(t, s, []uuid.UUID{other.ID, first.ID}, connectors.SidePerson, []uuid.UUID{ada})
	if all, err := s.ServerConnections(ctx, srv.ID); err != nil || !slices.Equal(ids(all, connectionID), []uuid.UUID{other.ID, bobs.ID, first.ID, org.ID}) {
		t.Errorf("the server's, by connection: %v, %v", ids(all, connectionID), err)
	}
	refused(t, s, again)
	accessesAndDeletion(t, s, other)
	wrote(t, w, 8)
}

// sameConnection compares what a sign-in stores, but its version and
// refresh.
func sameConnection(got, want connectors.Connection) bool {
	return got.ID == want.ID && got.ServerID == want.ServerID && got.Side == want.Side && got.OwnerID == want.OwnerID && got.Account == want.Account &&
		got.Subject == want.Subject && got.App == want.App && slices.Equal(got.Accesses, want.Accesses) && got.Issuer == want.Issuer &&
		got.TokenEndpoint == want.TokenEndpoint && got.RevocationEndpoint == want.RevocationEndpoint && got.ClientID == want.ClientID &&
		got.Resource == want.Resource && got.Scopes == want.Scopes && string(got.Sealed) == string(want.Sealed) &&
		sameTime(got.ExpiresAt, want.ExpiresAt) && got.ConnectedBy == want.ConnectedBy && got.ConnectedAt.Equal(want.ConnectedAt)
}

func sameTime(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}

// savedAgain signs first's side in again under another id: it takes the
// place of first, under first's id, a version up and not refreshed.
func savedAgain(t *testing.T, s connectors.Store, first connectors.Connection) connectors.Connection {
	t.Helper()
	again := newConnection(first.ServerID, first.Side, first.OwnerID, first.Account, first.ConnectedAt)
	again.Sealed, again.Subject, again.Issuer, again.RefreshedAt = []byte("sealed-again"), "sub-ada", "https://other.example", &at
	if id := save(t, s, again); id != first.ID {
		t.Errorf("a second sign-in is stored under the first's id: %v", id)
	}
	again.ID = first.ID
	got, err := s.Connection(t.Context(), first.ID)
	if err != nil || got.Version != 2 || got.RefreshedAt != nil || !sameConnection(got, again) {
		t.Errorf("signed in again: %+v, %v", got, err)
	}
	return again
}

func connected(t *testing.T, s connectors.Store, want []uuid.UUID, side connectors.Side, owners []uuid.UUID) {
	t.Helper()
	got, err := s.Connections(t.Context(), side, owners)
	if err != nil || !slices.Equal(ids(got, connectionID), want) {
		t.Errorf("the %s connections of %v, by connection: %v, %v; want %v", side, owners, ids(got, connectionID), err, want)
	}
}

// refused: a connection with an own app that is not there, or to a
// server not in the catalog, is not stored and writes nothing.
func refused(t *testing.T, s connectors.Store, c connectors.Connection) {
	t.Helper()
	ctx := t.Context()
	own := c
	own.ID, own.Account, own.App = uuid.NewV7(), "own@example.org", connectors.AppOwn
	if _, err := s.SaveConnection(ctx, own, changed); !errors.Is(err, connectors.ErrAppGone) {
		t.Errorf("a connection with an app that is gone: %v", err)
	}
	if _, err := s.Connection(ctx, own.ID); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("the connection with an app that is gone was stored: %v", err)
	}
	nowhere := newConnection(uuid.NewV7(), connectors.SidePerson, c.OwnerID, "", at)
	if _, err := s.SaveConnection(ctx, nowhere, changed); err == nil {
		t.Error("a connection to a server not in the catalog was stored")
	}
}

func accessesAndDeletion(t *testing.T, s connectors.Store, c connectors.Connection) {
	t.Helper()
	ctx := t.Context()
	if err := s.SetConnectionAccesses(ctx, c.ID, []string{"drive", "calendar"}, changed); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Connection(ctx, c.ID); err != nil || !slices.Equal(got.Accesses, []string{"drive", "calendar"}) || got.Version != 1 {
		t.Errorf("its accesses: %+v, %v", got, err)
	}
	if err := s.SetConnectionAccesses(ctx, uuid.NewV7(), nil, changed); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("accesses of an unknown connection: %v", err)
	}
	if err := s.DeleteConnection(ctx, c.ID, changed); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteConnection(ctx, c.ID, changed); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("a connection deleted twice: %v", err)
	}
	if _, err := s.Connection(ctx, c.ID); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("a deleted connection: %v", err)
	}
}

func refreshed(t *testing.T, s connectors.Store, w Written) {
	ctx := t.Context()
	srv := addServer(t, s, "drive")
	c := newConnection(srv.ID, connectors.SideChannel, uuid.NewV7(), "", at)
	c.Subject = "sub-1"
	save(t, s, c)
	later, expires := at.Add(time.Hour), at.Add(3*time.Hour)
	got, err := s.RefreshConnection(ctx, c.ID, later, func(stored connectors.Connection) (*connectors.Connection, error) {
		if stored.Version != 1 || string(stored.Sealed) != "sealed" {
			t.Errorf("renew got %+v", stored)
		}
		stored.Sealed, stored.ExpiresAt, stored.Account, stored.Issuer, stored.Version = []byte("renewed"), &expires, "else@example.org", "https://else.example", 9
		return &stored, nil
	})
	want := c
	want.Sealed, want.ExpiresAt = []byte("renewed"), &expires
	if err != nil || got.Version != 2 || !sameTime(got.RefreshedAt, &later) || !sameConnection(got, want) {
		t.Errorf("the refresh's answer: %+v, %v", got, err)
	}
	if stored, err := s.Connection(ctx, c.ID); err != nil || stored.Version != 2 || !sameTime(stored.RefreshedAt, &later) || !sameConnection(stored, want) {
		t.Errorf("stored after the refresh: %+v, %v", stored, err)
	}
	keeps(t, s, c.ID)
	if _, err := s.RefreshConnection(ctx, uuid.NewV7(), later, nil); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("a refresh of an unknown connection: %v", err)
	}
	granted(t, s, c)
	wrote(t, w, 2+5)
}

// keeps: a renewal that returns nothing, or fails, keeps the connection
// as it is and answers it.
func keeps(t *testing.T, s connectors.Store, id uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	got, err := s.RefreshConnection(ctx, id, at.Add(5*time.Hour), func(connectors.Connection) (*connectors.Connection, error) { return nil, nil })
	if err != nil || got.Version != 2 || string(got.Sealed) != "renewed" {
		t.Errorf("a refresh that renews nothing: %+v, %v", got, err)
	}
	boom := errors.New("boom")
	if _, err := s.RefreshConnection(ctx, id, at.Add(5*time.Hour), func(stored connectors.Connection) (*connectors.Connection, error) {
		stored.Sealed = []byte("lost")
		return &stored, boom
	}); !errors.Is(err, boom) {
		t.Errorf("a failed renewal: %v", err)
	}
	if stored, err := s.Connection(ctx, id); err != nil || stored.Version != 2 || string(stored.Sealed) != "renewed" {
		t.Errorf("after a failed renewal: %+v, %v", stored, err)
	}
}

// granted: a grant is held by another connection of the same subject,
// issuer and client; never by one without a subject.
func granted(t *testing.T, s connectors.Store, c connectors.Connection) {
	t.Helper()
	ctx := t.Context()
	if held, err := s.GrantHeld(ctx, c); err != nil || held {
		t.Errorf("a grant no other holds: %v, %v", held, err)
	}
	for _, other := range []func(*connectors.Connection){
		func(o *connectors.Connection) { o.Issuer = "https://other.example" },
		func(o *connectors.Connection) { o.ClientID = "other" },
		func(o *connectors.Connection) { o.Subject = "sub-2" },
		func(*connectors.Connection) {},
	} {
		o := newConnection(c.ServerID, connectors.SidePerson, uuid.NewV7(), "", at)
		o.Subject = c.Subject
		other(&o)
		save(t, s, o)
	}
	if held, err := s.GrantHeld(ctx, c); err != nil || !held {
		t.Errorf("a grant another connection holds: %v, %v", held, err)
	}
	c.ID, c.Subject = uuid.NewV7(), ""
	save(t, s, newConnection(c.ServerID, connectors.SidePerson, uuid.NewV7(), "", at))
	if held, err := s.GrantHeld(ctx, c); err != nil || held {
		t.Errorf("a grant without a subject: %v, %v", held, err)
	}
}
