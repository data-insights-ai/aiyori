// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
)

// all is a full server from this module's handlers; the rest is a nil
// interface one level deeper.
type all struct {
	*httpapi.Handlers
	*notifytest.ProposalsAPI
	others
}

type others struct{ api.StrictServerInterface }

// statusOf maps the module's errors as the api does, and chat's and the
// reminders', which pass through it, as their adapters do.
func statusOf(err error) int {
	if status, ok := httpapi.Status(err); ok {
		return status
	}
	if status, ok := notifytest.ProposalStatus(err); ok {
		return status
	}
	switch {
	case errors.Is(err, chat.ErrNotFound), errors.Is(err, reminders.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, chat.ErrForbidden), errors.Is(err, reminders.ErrForbidden), errors.Is(err, identity.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, chat.ErrInvalidInput), errors.Is(err, reminders.ErrInvalidInput):
		return http.StatusUnprocessableEntity
	case errors.Is(err, identity.ErrWrongRuntime): // the app's problem type
		return http.StatusConflict
	}
	return http.StatusInternalServerError
}

type client struct {
	t       *testing.T
	handler http.Handler
	chats   *chat.Service
	parts   chattest.Chats
	as      uuid.UUID
}

func newClient(t *testing.T, now time.Time, accounts memorytest.Accounts, runtimes ...identity.RuntimeTeller) *client {
	known := chattest.Accounts{}
	for id := range accounts.Enabled {
		known[id] = true
	}
	clock := func() time.Time { return now }
	chatStore := chattest.NewStore()
	chats := chat.NewService(chatStore, known, membackend.New(), chat.WithClock(clock))
	remindersService := reminders.NewService(reminderstest.NewStore(clock), chats, accounts.Accounts, reminders.WithClock(clock))
	service := memory.NewService(memorytest.NewStore(), chattest.WithParts(chats, chatStore), accounts, remindersService,
		memory.WithClock(clock), memory.WithHolds(records.New(chats, chatStore)))
	parts := memorytest.PartsOf(service)
	problem := func(w http.ResponseWriter, _ *http.Request, err error) { apitest.Error(w, err, statusOf(err)) }
	h := httpapi.NewHandlers(parts.Record, parts.Notes, teller(runtimes))
	strict := api.NewStrictHandlerWithOptions(all{Handlers: h, ProposalsAPI: notifytest.ProposalHandlers(h.Proposals())}, nil,
		api.StrictHTTPServerOptions{ResponseErrorHandlerFunc: problem, RequestErrorHandlerFunc: problem})
	routes := apitest.Routes(t, strict)
	c := &client{t: t, chats: chats, parts: chattest.WithParts(chats, chatStore)}
	c.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := identity.WithPrincipal(r.Context(), identity.Principal{UserID: c.as, Role: identity.RoleMember})
		routes.ServeHTTP(w, r.WithContext(ctx))
	})
	return c
}

func (c *client) do(method, path string, body any) *httptest.ResponseRecorder {
	c.t.Helper()
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			c.t.Fatal(err)
		}
	}
	req := httptest.NewRequestWithContext(context.Background(), method, "/api/v1"+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c.handler.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %d %s: %v", rec.Code, rec.Body, err)
	}
	return out
}

func TestTheEntryOperations(t *testing.T) {
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	ada, bot := uuid.NewV7(), uuid.NewV7()
	accounts := memorytest.NewAccounts(ada, bot)
	accounts.Assistants[bot] = uuid.UUID{}
	c := newClient(t, now, accounts)
	c.as = ada
	channel, message := c.said(ada, bot, "Ada ships it on Monday")

	c.as = bot
	proposed := c.do(http.MethodPost, "/channels/"+channel.ID.String()+"/entries", map[string]any{"entries": []map[string]any{
		{"kind": "actionItem", "text": "Ship it", "messageId": message.ID, "ownerId": ada},
	}})
	if proposed.Code != http.StatusCreated {
		t.Fatalf("propose: %d %s", proposed.Code, proposed.Body)
	}
	entry := decode[api.ChannelEntryList](t, proposed).Items[0]
	c.as = ada
	c.acceptThroughTheProposals(t, entry, channel.ID, bot, now)
	list := decode[api.ChannelEntryList](t, c.do(http.MethodGet, "/channels/"+channel.ID.String()+"/entries?state=confirmed&kind=actionItem", nil))
	if len(list.Items) != 1 || list.Items[0].OwnerId == nil || uuid.UUID(*list.Items[0].OwnerId) != ada {
		t.Fatalf("list: %+v", list.Items)
	}
	byAutomation := "/channels/" + channel.ID.String() + "/entries?by=automation&order=newest&messageId=" + message.ID.String()
	if list := decode[api.ChannelEntryList](t, c.do(http.MethodGet, byAutomation, nil)); len(list.Items) != 1 || list.Items[0].Id != entry.Id {
		t.Errorf("automation's of the message: %+v", list.Items)
	}
	elsewhere := "/channels/" + channel.ID.String() + "/entries?by=automation&messageId=" + uuid.NewV7().String()
	if list := decode[api.ChannelEntryList](t, c.do(http.MethodGet, elsewhere, nil)); len(list.Items) != 0 {
		t.Errorf("automation's of another message: %+v", list.Items)
	}
	rec := c.do(http.MethodPatch, "/channel-entries/"+entry.Id.String(), map[string]any{"closed": true})
	if rec.Code != http.StatusOK || !decode[api.ChannelEntry](t, rec).Closed {
		t.Errorf("done: %d %s", rec.Code, rec.Body)
	}
	if rec := c.do(http.MethodDelete, "/channel-entries/"+entry.Id.String(), nil); rec.Code != http.StatusNoContent {
		t.Errorf("delete: %d", rec.Code)
	}
	if rec := c.do(http.MethodDelete, "/channel-entries/"+entry.Id.String(), nil); rec.Code != http.StatusNotFound {
		t.Errorf("delete again: %d", rec.Code)
	}
}

func TestTheNoteOperations(t *testing.T) {
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	ada, bob, mine := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	accounts := memorytest.NewAccounts(ada, bob, mine)
	accounts.Assistants[mine] = ada
	c := newClient(t, now, accounts)
	c.as = ada
	created := c.do(http.MethodPost, "/agents/"+mine.String()+"/notes", map[string]any{"text": "Answer in German"})
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	note := decode[api.AgentNote](t, created)
	if rec := c.do(http.MethodPatch, "/agent-notes/"+note.Id.String(), map[string]any{"text": "Answer in English"}); rec.Code != http.StatusOK {
		t.Errorf("update: %d", rec.Code)
	}
	list := decode[api.AgentNoteList](t, c.do(http.MethodGet, "/agents/"+mine.String()+"/notes", nil))
	if len(list.Items) != 1 || list.Items[0].Text != "Answer in English" {
		t.Errorf("list: %+v", list.Items)
	}
	c.as = bob
	if rec := c.do(http.MethodGet, "/agents/"+mine.String()+"/notes", nil); rec.Code != http.StatusNotFound {
		t.Errorf("Bob lists: %d", rec.Code)
	}
	if rec := c.do(http.MethodDelete, "/agent-notes/"+note.Id.String(), nil); rec.Code != http.StatusNotFound {
		t.Errorf("Bob deletes: %d", rec.Code)
	}
	c.as = ada
	if rec := c.do(http.MethodDelete, "/agent-notes/"+note.Id.String(), nil); rec.Code != http.StatusNoContent {
		t.Errorf("delete: %d", rec.Code)
	}
}

// said is a public channel of author's that member joined, with author's
// message in it, written through chat's service.
func (c *client) said(author, member uuid.UUID, markdown string) (chat.ChannelView, chat.MessageView) {
	c.t.Helper()
	as := func(id uuid.UUID) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: identity.RoleMember})
	}
	channel, err := c.parts.CreateChannel(as(author), channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		c.t.Fatal(err)
	}
	message, err := c.parts.Post(as(author), channel.ID, chat.NewMessage{Markdown: markdown})
	if err != nil {
		c.t.Fatal(err)
	}
	if _, err := c.parts.Join(as(member), channel.ID); err != nil {
		c.t.Fatal(err)
	}
	return channel, message
}

// teller is the first of runtimes, nil for none.
func teller(runtimes []identity.RuntimeTeller) identity.RuntimeTeller {
	if len(runtimes) == 0 {
		return nil
	}
	return runtimes[0]
}

// managedElsewhere manages one agent of the other runtime.
type managedElsewhere struct{ id uuid.UUID }

func (m managedElsewhere) WrongRuntime(_ context.Context, id uuid.UUID, _ identity.Runtime) error {
	if id == m.id {
		return identity.ErrWrongRuntime
	}
	return nil
}

// An external agent's notes answer wrongRuntime to whoever manages it,
// and not found for every other id, as before (ADR 0040).
func TestNotesOfTheOtherRuntimeAnswerWrongRuntime(t *testing.T) {
	ada, outside := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC), memorytest.NewAccounts(ada), managedElsewhere{outside})
	c.as = ada
	if rec := c.do(http.MethodGet, "/agents/"+outside.String()+"/notes", nil); rec.Code != http.StatusConflict {
		t.Errorf("the manager: %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/agents/"+uuid.NewV7().String()+"/notes", nil); rec.Code != http.StatusNotFound {
		t.Errorf("any other id: %d", rec.Code)
	}
}

// acceptThroughTheProposals has the assistant find nothing to decide and
// the person in c accept the proposed action item among their proposals,
// with its due date; it is gone from them after.
func (c *client) acceptThroughTheProposals(t *testing.T, entry api.ChannelEntry, channelID, bot uuid.UUID, now time.Time) {
	t.Helper()
	ada := c.as
	acceptance := "/proposals/" + entry.Id.String() + "/acceptance"
	c.as = bot
	if rec := c.do(http.MethodPost, acceptance, nil); rec.Code != http.StatusNotFound {
		t.Errorf("the assistant accepts: %d", rec.Code)
	}
	if list := decode[api.ProposalList](t, c.do(http.MethodGet, "/proposals", nil)); len(list.Items) != 0 {
		t.Errorf("the assistant's proposals: %+v", list.Items)
	}
	c.as = ada
	waiting := decode[api.ProposalList](t, c.do(http.MethodGet, "/proposals?kind=recordEntry&channelId="+channelID.String(), nil))
	if len(waiting.Items) != 1 || waiting.Items[0].Id != entry.Id || waiting.Items[0].ProposedBy.String() != bot.String() ||
		waiting.Items[0].Details["text"] != "Ship it" {
		t.Fatalf("ada's proposals: %+v", waiting.Items)
	}
	if rec := c.do(http.MethodPost, acceptance, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("accepted without a date: %d %s", rec.Code, rec.Body)
	}
	confirmed := c.do(http.MethodPost, acceptance, map[string]any{"edits": map[string]any{"dueAt": now.Add(72 * time.Hour)}})
	if confirmed.Code != http.StatusOK || decode[api.ProposalOutcome](t, confirmed).Details["state"] != "confirmed" {
		t.Fatalf("accept: %d %s", confirmed.Code, confirmed.Body)
	}
	if list := decode[api.ProposalList](t, c.do(http.MethodGet, "/proposals", nil)); len(list.Items) != 0 {
		t.Errorf("after the acceptance: %+v", list.Items)
	}
}
