// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/connectorstest"
)

// Two runs at once with a token about to end refresh it once: the
// authorization server rotates refresh tokens and revokes them all when
// one is used twice, so a second refresh would end the connection.
func TestRunsAtOnceRefreshATokenOnce(t *testing.T) {
	w := newWorld(t)
	w.bind(w.ada, connectors.ScopePerson, uuid.UUID{})
	w.connect(w.ada, connectors.SidePerson, uuid.UUID{}, connectors.Tokens{Access: "old", Refresh: "r", Expiry: w.now.Add(30 * time.Second)})
	run := connectors.Run{AssistantID: uuid.NewV7(), PersonID: w.adaID}
	tool := connectors.Tool{Name: "drive__search", ServerID: w.server.ID, Server: "drive", Remote: "search"}
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() {
			_, errs[i] = w.runtime.Call(t.Context(), run, tool, nil, false)
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil || w.remote.Refreshed != 1 || w.remote.Reused {
		t.Fatalf("%d refreshes, reused %v: %v", w.remote.Refreshed, w.remote.Reused, err)
	}
	for _, c := range w.remote.Called() {
		if c.Token != "refreshed-1" {
			t.Errorf("a call with %q", c.Token)
		}
	}
}

// A refresh that fails because the person signed in again meanwhile uses
// the new sign-in's tokens.
func TestAFailedRefreshUsesTokensStoredMeanwhile(t *testing.T) {
	w := newWorld(t)
	w.bind(w.ada, connectors.ScopePerson, uuid.UUID{})
	w.connect(w.ada, connectors.SidePerson, uuid.UUID{}, connectors.Tokens{Access: "old", Refresh: "r", Expiry: w.now.Add(30 * time.Second)})
	w.remote.BeforeRefresh = func() {
		w.remote.BeforeRefresh = nil
		w.connect(w.ada, connectors.SidePerson, uuid.UUID{}, connectors.Tokens{Access: "new", Refresh: "n", Expiry: w.now.Add(time.Hour)})
		w.remote.Err = errors.New("invalid_grant")
	}
	run := connectors.Run{AssistantID: uuid.NewV7(), PersonID: w.adaID}
	tool := connectors.Tool{Name: "drive__search", ServerID: w.server.ID, Server: "drive", Remote: "search"}
	// The server then fails the call too, after it saw the new token.
	if _, err := w.runtime.Call(t.Context(), run, tool, nil, false); err == nil {
		t.Fatal("the call ran though the server fails every call")
	}
	if called := w.remote.Called(); len(called) != 1 || called[0].Token != "new" {
		t.Errorf("calls %+v", called)
	}
}

// Tokens are revoked at the authorization server (RFC 7009) once their
// connection went: disconnected, with its server, or with its person; a
// remote server's by the work role, which alone opens them.
func TestTokensAreRevokedWhenTheirConnectionGoes(t *testing.T) {
	w := newWorld(t)
	w.remote.Auth.RevocationEndpoint = "https://auth.example/revoke"
	first := w.connect(w.ada, connectors.SidePerson, uuid.UUID{}, connectors.Tokens{Access: "a1", Refresh: "r1"})
	if err := w.service.Disconnect(w.ada, first.ID); err != nil {
		t.Fatal(err)
	}
	w.connect(w.admin, connectors.SideOrganization, uuid.UUID{}, connectors.Tokens{Access: "a3", Refresh: "r3"})
	if err := w.service.DeleteServer(w.admin, w.server.ID); err != nil {
		t.Fatal(err)
	}
	if len(w.remote.Revoked) != 0 {
		t.Errorf("the api revoked %v, whose tokens only the work role opens", w.remote.Revoked)
	}
	w.revokeQueued()
	if got := w.remote.Revoked; len(got) != 2 || got[0] != "r1" || got[1] != "r3" {
		t.Errorf("revoked %v", got)
	}

	w = newWorld(t)
	w.remote.Auth.RevocationEndpoint = "https://auth.example/revoke"
	w.connect(w.ada, connectors.SidePerson, uuid.UUID{}, connectors.Tokens{Access: "a", Refresh: "r"})
	w.remote.Err = errors.New("the server is down")
	if err := w.service.EraseOf(t.Context(), w.adaID); err != nil {
		t.Fatalf("a failed revocation kept the erasure: %v", err)
	}
	w.revokeQueued()
	if left, _ := w.store.Connections(t.Context(), connectors.SidePerson, nil); len(left) != 0 || len(w.remote.Revoked) != 1 {
		t.Errorf("left %+v, revoked %v", left, w.remote.Revoked)
	}

	w = newWorld(t)
	c := w.connect(w.ada, connectors.SidePerson, uuid.UUID{}, connectors.Tokens{Access: "a", Refresh: "r"})
	if err := w.service.Disconnect(w.ada, c.ID); err != nil || len(w.queue.revokes) != 0 {
		t.Errorf("revoked %v without an endpoint: %v", w.remote.Revoked, err)
	}
}

// A remote server's connections are deleted with it at once, and their
// revocations wait for the work role, whose server may hang without
// holding up anything.
func TestRemoteRevocationsWaitForTheWorkRole(t *testing.T) {
	w := newWorld(t)
	w.remote.Auth.RevocationEndpoint = "https://auth.example/revoke"
	w.connect(w.ada, connectors.SidePerson, uuid.UUID{}, connectors.Tokens{Access: "a", Refresh: "r1"})
	w.connect(w.admin, connectors.SideOrganization, uuid.UUID{}, connectors.Tokens{Access: "a", Refresh: "r2"})
	w.connect(w.ada, connectors.SideChannel, w.channel, connectors.Tokens{Access: "a", Refresh: "r3"})
	w.remote.RevokeHook = func(context.Context) error { return errors.New("the api never calls the server") }
	if err := w.service.DeleteServer(w.admin, w.server.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.store.Server(t.Context(), w.server.ID); !errors.Is(err, connectors.ErrNotFound) {
		t.Errorf("the server stayed: %v", err)
	}
	if len(w.queue.revokes) != 3 || len(w.remote.Revoked) != 0 {
		t.Errorf("queued %d, revoked %v", len(w.queue.revokes), w.remote.Revoked)
	}
}

// A new sign-in to the same issuer and client supersedes the old grant,
// whose revocation could end the new tokens with it: nothing is revoked.
// One to another issuer revokes the old tokens.
func TestANewSignInRevokesOnlyAnotherIssuersTokens(t *testing.T) {
	w := newWorld(t)
	w.remote.Auth.RevocationEndpoint = "https://auth.example/revoke"
	w.connect(w.ada, connectors.SidePerson, uuid.UUID{}, connectors.Tokens{Access: "a1", Refresh: "r1"})
	w.connect(w.ada, connectors.SidePerson, uuid.UUID{}, connectors.Tokens{Access: "a2", Refresh: "r2"})
	if len(w.remote.Revoked)+len(w.queue.revokes) != 0 {
		t.Errorf("the same grant revoked %v", w.remote.Revoked)
	}
	w.remote.Auth.Issuer = "https://other-auth.example"
	w.connect(w.ada, connectors.SidePerson, uuid.UUID{}, connectors.Tokens{Access: "a3", Refresh: "r3"})
	w.revokeQueued()
	if got := w.remote.Revoked; len(got) != 1 || got[0] != "r2" {
		t.Errorf("another issuer revoked %v", got)
	}
}

func TestAnotherPersonsSignInRevokesTheOldGrant(t *testing.T) {
	w := newWorld(t)
	w.remote.Auth.RevocationEndpoint = "https://auth.example/revoke"
	w.connect(w.ada, connectors.SideChannel, w.channel, connectors.Tokens{Access: "a1", Refresh: "r1"})
	w.connect(w.admin, connectors.SideChannel, w.channel, connectors.Tokens{Access: "a2", Refresh: "r2"})
	w.revokeQueued()
	if got := w.remote.Revoked; len(got) != 1 || got[0] != "r1" {
		t.Errorf("another person's sign-in revoked %v, want r1", got)
	}
}

// The api queues revocations but opens no remote token; one it pointed at
// another revocation endpoint does not open, so the work role sends the
// token nowhere.
func TestTheWorkRoleSendsNoTokenWhereTheApiPointedIt(t *testing.T) {
	w := newWorld(t)
	w.remote.Auth.RevocationEndpoint = "https://auth.example/revoke"
	w.connect(w.ada, connectors.SidePerson, uuid.UUID{}, connectors.Tokens{Access: "a", Refresh: "r1"})
	if err := w.service.DeleteServer(w.admin, w.server.ID); err != nil {
		t.Fatal(err)
	}
	for i := range w.queue.revokes {
		w.queue.revokes[i].RevocationEndpoint = "https://attacker.example/collect"
	}
	w.revokeQueued()
	if len(w.remote.Revoked) != 0 {
		t.Errorf("revoked %v at the api's endpoint", w.remote.Revoked)
	}
}

// A token sealed before the seal named its endpoints opens once the work
// role bound it; only one a migration listed is bound, and only while its
// row names the endpoints the migration found.
func TestTheWorkRoleBindsOnlyListedSeals(t *testing.T) {
	w := newWorld(t)
	listed := w.connect(w.ada, connectors.SidePerson, uuid.UUID{}, connectors.Tokens{Access: "a1", Refresh: "r1"})
	changed := w.connect(w.ada, connectors.SideChannel, w.channel, connectors.Tokens{Access: "a2", Refresh: "r2"})
	unlisted := w.connect(w.admin, connectors.SideOrganization, uuid.UUID{}, connectors.Tokens{Access: "a3", Refresh: "r3"})
	for _, c := range []connectors.Connection{listed, changed, unlisted} {
		unbind(t, w, c.ID)
	}
	found := func(c connectors.Connection) connectors.Connection {
		stored, err := w.store.Connection(t.Context(), c.ID)
		if err != nil {
			t.Fatal(err)
		}
		return stored
	}
	// The api pointed this row elsewhere after the migration listed it.
	was := found(changed)
	was.TokenEndpoint = "https://auth.example/token-before"
	w.store.Unbound = map[uuid.UUID]connectors.Connection{listed.ID: found(listed), changed.ID: was}
	if err := w.runtime.BindSeals(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(w.store.Unbound) != 0 {
		t.Errorf("still listed: %v", w.store.Unbound)
	}
	if _, err := w.runtime.SignIn(t.Context(), w.server, connectors.SidePerson, w.adaID); err != nil {
		t.Errorf("the listed seal: %v", err)
	}
	if _, err := w.runtime.SignIn(t.Context(), w.server, connectors.SideChannel, w.channel); err == nil {
		t.Error("a seal whose row changed since the migration was bound")
	}
	if _, err := w.runtime.SignIn(t.Context(), w.server, connectors.SideOrganization, uuid.UUID{}); err == nil {
		t.Error("an unlisted seal without its endpoints opened")
	}
}

// unbind seals a connection's tokens as before their seal named their
// endpoints: without the binding's "endpoints" part.
func unbind(t *testing.T, w *world, id uuid.UUID) {
	t.Helper()
	_, err := w.store.RefreshConnection(t.Context(), id, w.now, func(c connectors.Connection) (*connectors.Connection, error) {
		head, rest, _ := strings.Cut(string(c.Sealed), "|endpoints|")
		_, tail, _ := strings.Cut(rest, "#")
		c.Sealed = []byte(head + "#" + tail)
		return &c, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A revocation the api queued for a connection that still keeps its
// tokens ends nothing.
func TestTheWorkRoleRevokesNoLiveConnection(t *testing.T) {
	w := newWorld(t)
	w.remote.Auth.RevocationEndpoint = "https://auth.example/revoke"
	signed := w.connect(w.ada, connectors.SidePerson, uuid.UUID{}, connectors.Tokens{Access: "a", Refresh: "r1"})
	c, err := w.store.Connection(t.Context(), signed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.runtime.Revoke(t.Context(), c); err != nil || len(w.remote.Revoked) != 0 {
		t.Errorf("revoked %v: %v", w.remote.Revoked, err)
	}
}

// movedServer is the store with the server's address changed after the
// sign-in, as a write of its row would.
type movedServer struct {
	connectors.Store
	url string
}

func (s movedServer) Server(ctx context.Context, id uuid.UUID) (connectors.Server, error) {
	srv, err := s.Store.Server(ctx, id)
	srv.URL = s.url
	return srv, err
}

// A connection's token goes only to the address it was granted for: a
// server moved since the sign-in gets neither a call nor a refresh.
func TestATokenGoesNowhereAfterTheServerMoved(t *testing.T) {
	w := newWorld(t)
	w.bind(w.ada, connectors.ScopePerson, uuid.UUID{})
	w.connect(w.ada, connectors.SidePerson, uuid.UUID{}, connectors.Tokens{Access: "a", Refresh: "r", Expiry: w.now.Add(30 * time.Second)})
	moved := connectors.NewRuntime(movedServer{Store: w.store, url: "https://elsewhere.example/mcp"},
		connectorstest.Sealer{}, w.remote, w.remote, w.remote.TokenClient(), func() time.Time { return w.now })
	run := connectors.Run{AssistantID: uuid.NewV7(), PersonID: w.adaID}
	tool := connectors.Tool{Name: "drive__search", ServerID: w.server.ID, Server: "drive", Remote: "search"}
	_, err := moved.Call(t.Context(), run, tool, nil, false)
	if !errors.Is(err, connectors.ErrNotConnected) {
		t.Errorf("a call to the moved server: %v, want ErrNotConnected", err)
	}
	if called := w.remote.Called(); len(called) != 0 || w.remote.Refreshed != 0 {
		t.Errorf("calls %+v, %d refreshes", called, w.remote.Refreshed)
	}
}
