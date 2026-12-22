// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"cmp"
	"crypto/rand"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/httpx/v2/middleware/requestid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identityhttp "github.com/data-insights-ai/aiyori/internal/identity/httpapi"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
)

// closedToGuests is the scopes middleware's refusal of a guest.
const closedToGuests = "closed to guests"

// guestWorld is a guest in one private channel of Ada's, beside a public
// channel of hers with a message and a file, and Bob, a member who shares
// no channel with the guest.
type guestWorld struct {
	app                          testApp
	token                        string
	ada, bob, gus                uuid.UUID
	public, project              uuid.UUID
	message, attachment, ownPost uuid.UUID
}

func newGuestWorld(t *testing.T) guestWorld {
	t.Helper()
	accounts := identitytest.NewStore()
	w := guestWorld{app: newTestApp(t, accounts, "dev"), ada: uuid.NewV7(), bob: uuid.NewV7(), gus: uuid.NewV7()}
	for i, u := range []identity.User{
		{ID: w.ada, Email: "ada@example.org", DisplayName: "Ada", Role: identity.RoleAdmin},
		{ID: w.bob, Email: "bob@example.org", DisplayName: "Bob", Role: identity.RoleMember},
		{ID: w.gus, Email: "gus@partner.example", DisplayName: "Gus", Role: identity.RoleGuest},
	} {
		u.Kind, u.Handle, u.CreatedAt = identity.KindPerson, []byte{byte(i + 1)}, time.Now()
		if err := accounts.InsertUser(t.Context(), u); err != nil {
			t.Fatal(err)
		}
	}
	// A guest without terms signs in nowhere (identity.signsIn).
	err := accounts.AdmitGuest(t.Context(), identity.Guest{UserID: w.gus, ExpiresAt: time.Now().Add(24 * time.Hour), InvitedBy: &w.ada, CreatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	ada := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.ada, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	channel := func(name string, kind chat.Kind) uuid.UUID {
		c, err := w.app.chatParts.Channels.CreateChannel(ada, channels.NewChannel{Name: name, Kind: kind})
		if err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	w.public, w.project = channel("general", chat.KindPublic), channel("project", chat.KindPrivate)
	if _, err := w.app.chatParts.Channels.AddMember(ada, w.project, w.gus); err != nil {
		t.Fatal(err)
	}
	upload, err := w.app.chatParts.Files.Upload(ada, w.public, chat.Upload{Name: "a.txt", Body: strings.NewReader("a")})
	if err != nil {
		t.Fatal(err)
	}
	m, err := w.app.chatParts.Messages.Post(ada, w.public, chat.NewMessage{Markdown: "hello everyone", AttachmentIDs: []uuid.UUID{upload.ID}})
	if err != nil {
		t.Fatal(err)
	}
	own, err := w.app.chatParts.Messages.Post(ada, w.project, chat.NewMessage{Markdown: "hello project"})
	if err != nil {
		t.Fatal(err)
	}
	w.message, w.attachment, w.ownPost = m.ID, upload.ID, own.ID
	token, hash, err := identity.NewToken(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := accounts.InsertSession(t.Context(), identity.Session{ID: uuid.NewV7(), TokenHash: hash, UserID: w.gus, UserAgent: "test",
		CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	w.token = token
	return w
}

// call calls the API in the guest's browser session.
func (w guestWorld) call(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, "/api/v1"+path, strings.NewReader(body))
	req.AddCookie(&http.Cookie{Name: identityhttp.CookieName, Value: w.token})
	req.Header.Set("Origin", "https://chat.example")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	requestid.WithRequestID(w.app.handler).ServeHTTP(rec, req)
	return rec
}

// guestReaches are the open operations that succeed for a request naming
// the public channel, its message or its file while revealing nothing:
// unsaving takes a save of the caller's own, which it does not have; the
// reads by id and the searches answer, without what they name. Every other
// open operation naming them must not succeed: chat reads a guest no
// public channel it is not in.
var guestReaches = map[string]bool{"UnsaveMessage": true, "GetMessages": true, "GetChannels": true, "SearchMessages": true, "SearchWorkspace": true}

// namingPublic are the bodies and queries that name the public channel or
// its message outside the path, in place of the walk's usual ones.
func (w guestWorld) namingPublic(bodies map[string]string) map[string]string {
	later := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	bodies["CreateReminder"] = `{"messageId":"` + w.message.String() + `","remindAt":"` + later + `"}`
	bodies["ScheduleMessage"] = `{"channelId":"` + w.public.String() + `","markdown":"x","sendAt":"` + later + `"}`
	bodies["SaveDraft"] = `{"channelId":"` + w.public.String() + `","markdown":"x"}`
	return map[string]string{
		"GetMessages": "?messageIds=" + w.message.String(), "GetChannels": "?id=" + w.public.String(),
		"SearchMessages": "?q=hello+in:" + w.public.String(), "SearchWorkspace": "?q=hello+in:" + w.public.String(),
	}
}

// names reports whether a request names the public channel, its message
// or its file anywhere: path, query or body.
func (w guestWorld) names(request string) bool {
	for _, id := range []uuid.UUID{w.public, w.message, w.attachment} {
		if strings.Contains(request, id.String()) {
			return true
		}
	}
	return false
}

// endsSession are open operations that end the guest's own session or
// account, which the walk leaves out so it goes on signed in.
var endsSession = map[string]bool{"Logout": true, "RevokeAllMySessions": true, "DeleteMyAccount": true}

// Every operation of the contract, in a guest's browser session (docs/explanation/guests.md). One without x-guests is refused (403) by the scopes middleware
// before its handler runs, or by the contract's own check of the request
// (400) before that; a new operation is closed until it declares
// x-guests. An open one that names the public channel or what is in it
// does not succeed, as chat reads it no public channel.
func TestAGuestReachesOnlyTheOperationsOpenToGuests(t *testing.T) {
	t.Parallel()
	w := newGuestWorld(t)
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{
		"{channelId}": w.public.String(), "{messageId}": w.message.String(),
		"{attachmentId}": w.attachment.String(), "{userId}": w.bob.String(),
		"{emoji}": "%F0%9F%91%8D", "{name}": "shipit", "{gifId}": "abc", "{position}": "0", "{index}": "0",
	}
	bodies := keyWorld{owner: w.ada, bob: w.bob, allowed: w.public, message: w.message}.bodies()
	queries := w.namingPublic(bodies)
	tokenOnly := tokenOnlyOperations(bodies)
	open, closed := 0, 0
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			if endsSession[op.OperationID] {
				continue
			}
			target := fill(path, ids) + cmp.Or(queries[op.OperationID], queryOf(op.OperationID, ids))
			body, ok := bodies[op.OperationID]
			if !ok && method != http.MethodGet && method != http.MethodDelete {
				body = "{}"
			}
			rec := w.call(t, method, target, body)
			if op.Extensions["x-guests"] == true {
				open++
				openToGuests(t, op.OperationID, target, w.names(target+body), rec)
			} else if _, tokenAlone := tokenOnly[op.OperationID]; !tokenAlone {
				closed++
				closedToGuest(t, op.OperationID, target, rec)
			}
		}
	}
	if open < 100 || closed < 100 {
		t.Errorf("walked %d open and %d closed operations; the contract has more", open, closed)
	}
	w.seesOnlyItsChannelsAndPeople(t)
}

// closedToGuest holds a closed operation's answer to the middleware's
// refusal, or the contract's own of the request before it.
func closedToGuest(t *testing.T, id, target string, rec *httptest.ResponseRecorder) {
	t.Helper()
	refused := rec.Code == http.StatusForbidden && strings.Contains(rec.Body.String(), closedToGuests)
	malformed := rec.Code == http.StatusBadRequest && strings.Contains(rec.Body.String(), "breaks the contract")
	if !refused && !malformed {
		t.Errorf("%s %s is closed to guests: %d %s", id, target, rec.Code, rec.Body)
	}
}

// openToGuests holds an open operation's answer: never the middleware's
// refusal, and, where the request names the public channel or what is in
// it, no success, or for those that answer anyway (guestReaches) nothing
// of the channel: neither its name nor its message.
func openToGuests(t *testing.T, id, target string, namesPublic bool, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code == http.StatusForbidden && strings.Contains(rec.Body.String(), closedToGuests) {
		t.Errorf("%s is open to guests but refused: %s", id, rec.Body)
	}
	if !namesPublic || rec.Code >= 300 {
		return
	}
	shows := strings.Contains(rec.Body.String(), "hello everyone") || strings.Contains(rec.Body.String(), `"general"`)
	if !guestReaches[id] || shows {
		t.Errorf("%s %s reached the public channel: %d %s", id, target, rec.Code, rec.Body)
	}
}

// seesOnlyItsChannelsAndPeople reads the listings a guest's app shows.
func (w guestWorld) seesOnlyItsChannelsAndPeople(t *testing.T) {
	t.Helper()
	var mine api.ChannelList
	if err := json.Unmarshal(w.call(t, http.MethodGet, "/channels", "").Body.Bytes(), &mine); err != nil {
		t.Fatal(err)
	}
	if len(mine.Items) != 1 || uuid.UUID(mine.Items[0].Id) != w.project {
		t.Errorf("its channels: %+v", mine.Items)
	}
	var found api.SearchResults
	if err := json.Unmarshal(w.call(t, http.MethodGet, "/search/messages?q=hello", "").Body.Bytes(), &found); err != nil {
		t.Fatal(err)
	}
	if len(found.Items) != 1 || uuid.UUID(found.Items[0].Message.Id) != w.ownPost {
		t.Errorf("search hits %+v, want only its own channel's", found.Items)
	}
	var people api.DirectoryEntryList
	if err := json.Unmarshal(w.call(t, http.MethodGet, "/directory", "").Body.Bytes(), &people); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range people.Items {
		names = append(names, p.DisplayName)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"Ada", "Gus"}) {
		t.Errorf("directory %v, want its co-members", names)
	}
}
