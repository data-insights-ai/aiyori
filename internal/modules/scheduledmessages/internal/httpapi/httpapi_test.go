// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"
	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/draftstest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/scheduledmessagestest"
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

// chatStatus maps chat's errors, which pass through the module, as chat's
// adapter does.
func chatStatus(err error) int {
	switch {
	case errors.Is(err, chat.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, chat.ErrForbidden), errors.Is(err, identity.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, chat.ErrInvalidInput):
		return http.StatusUnprocessableEntity
	case errors.Is(err, chat.ErrConflict):
		return http.StatusConflict
	}
	return http.StatusInternalServerError
}

type client struct {
	t        *testing.T
	handler  http.Handler
	service  *scheduledmessages.Service
	chats    *chat.Service
	parts    chattest.Chats
	accounts moduletest.Accounts
	as       uuid.UUID
}

// message shows a message as the answer's required fields need it; the
// module gets chat's own view through module.Core.Message.
func message(_ context.Context, m chat.MessageView) api.Message {
	return api.Message{
		Id: types.UUID(m.ID), ChannelId: types.UUID(m.ChannelID), AuthorId: types.UUID(m.AuthorID), AuthorKind: api.Kind(m.AuthorKind),
		Markdown: m.Markdown, CreatedAt: m.CreatedAt, Attachments: []api.Attachment{}, Reactions: []api.Reaction{},
	}
}

func newClient(t *testing.T, now time.Time, people ...uuid.UUID) *client {
	known := chattest.Accounts{}
	enabled := moduletest.NewAccounts(people...)
	for _, id := range people {
		known[id] = true
	}
	clock := func() time.Time { return now }
	chatStore := chattest.NewStore()
	chats := chat.NewService(chatStore, known, membackend.New(), chat.WithClock(clock))
	posts := messages.New(chats, chatStore)
	service := scheduledmessages.NewService(scheduledmessagestest.NewStore(clock), posts, files.New(chats, chatStore), enabled, scheduledmessages.WithClock(clock))
	d := drafts.NewService(draftstest.NewStore(), posts)
	r := reminders.NewService(reminderstest.NewStore(clock), chats, enabled)
	problem := func(w http.ResponseWriter, _ *http.Request, err error) {
		status, ok := httpapi.Status(err)
		if !ok {
			status, ok = notifytest.ProposalStatus(err)
		}
		if !ok {
			status = chatStatus(err)
		}
		apitest.Error(w, err, status)
	}
	h := httpapi.NewHandlers(service, d, r, message)
	strict := api.NewStrictHandlerWithOptions(all{Handlers: h, ProposalsAPI: notifytest.ProposalHandlers(h.Proposals())}, nil,
		api.StrictHTTPServerOptions{ResponseErrorHandlerFunc: problem, RequestErrorHandlerFunc: problem})
	routes := apitest.Routes(t, strict)
	c := &client{t: t, service: service, chats: chats, parts: chattest.WithParts(chats, chatStore), accounts: enabled}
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
		t.Fatalf("decode %s: %v", rec.Body, err)
	}
	return out
}

func TestTheScheduleOperations(t *testing.T) {
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, now, ada, bob)
	c.as = ada
	channel, _ := c.said("hi")

	sendAt := now.Add(time.Hour)
	created := c.do(http.MethodPost, "/scheduled-messages", map[string]any{"channelId": channel.Id, "markdown": "later", "sendAt": sendAt})
	if created.Code != http.StatusCreated {
		t.Fatalf("schedule: %d %s", created.Code, created.Body)
	}
	scheduled := decode[api.ScheduledMessage](t, created)
	if rec := c.do(http.MethodPatch, "/scheduled-messages/"+scheduled.Id.String(), map[string]any{"markdown": "later still"}); rec.Code != http.StatusOK {
		t.Errorf("edit: %d %s", rec.Code, rec.Body)
	}
	list := decode[api.ScheduledMessageList](t, c.do(http.MethodGet, "/scheduled-messages", nil))
	if len(list.Items) != 1 || list.Items[0].Markdown != "later still" {
		t.Errorf("list: %+v", list.Items)
	}

	c.as = bob
	for path, want := range map[string]int{
		"/scheduled-messages/" + scheduled.Id.String(): http.StatusNotFound,
	} {
		if rec := c.do(http.MethodGet, path, nil); rec.Code != want {
			t.Errorf("bob gets %s: %d", path, rec.Code)
		}
	}
	rec := c.do(http.MethodPost, "/scheduled-messages", map[string]any{"channelId": channel.Id, "markdown": "x", "sendAt": sendAt})
	if rec.Code != http.StatusForbidden {
		t.Errorf("not a member: %d", rec.Code)
	}

	c.as = ada
	if rec := c.do(http.MethodDelete, "/scheduled-messages/"+scheduled.Id.String(), nil); rec.Code != http.StatusNoContent {
		t.Errorf("cancel: %d", rec.Code)
	}
}

// A message scheduled with an upload answers with it; an id that is no
// upload of the caller is a 422.
func TestAScheduledMessageTakesFiles(t *testing.T) {
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	ada := uuid.NewV7()
	c := newClient(t, now, ada)
	c.as = ada
	channel, _ := c.said("hi")
	as := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	file, err := c.parts.Upload(as, uuid.UUID(channel.Id), chat.Upload{Name: "plan.txt", Body: strings.NewReader("plan")})
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"channelId": channel.Id, "markdown": "the plan", "sendAt": now.Add(time.Hour), "attachmentIds": []uuid.UUID{file.ID}}
	created := c.do(http.MethodPost, "/scheduled-messages", body)
	if created.Code != http.StatusCreated {
		t.Fatalf("schedule: %d %s", created.Code, created.Body)
	}
	if got := decode[api.ScheduledMessage](t, created); got.AttachmentIds == nil || len(*got.AttachmentIds) != 1 || uuid.UUID((*got.AttachmentIds)[0]) != file.ID {
		t.Errorf("answer: %+v", got.AttachmentIds)
	}
	body["attachmentIds"] = []uuid.UUID{uuid.NewV7()}
	if rec := c.do(http.MethodPost, "/scheduled-messages", body); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("an unknown upload: %d %s", rec.Code, rec.Body)
	}
}

// ref is what the tests use of a channel or a message: its id.
type ref struct{ Id types.UUID }

// said is a public channel of the caller's with their message in it,
// written through chat's service.
func (c *client) said(markdown string) (ref, ref) {
	c.t.Helper()
	as := identity.WithPrincipal(context.Background(), identity.Principal{UserID: c.as, Role: identity.RoleMember})
	channel, err := c.parts.CreateChannel(as, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		c.t.Fatal(err)
	}
	message, err := c.parts.Post(as, channel.ID, chat.NewMessage{Markdown: markdown})
	if err != nil {
		c.t.Fatal(err)
	}
	return ref{types.UUID(channel.ID)}, ref{types.UUID(message.ID)}
}
