// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/labels"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/grouplinks"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/chat/httpapi"
	"github.com/data-insights-ai/aiyori/internal/chat/organizing"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/chat/presence/presencetest"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/chat/sidebar"
	"github.com/data-insights-ai/aiyori/internal/chat/statistics"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// all is a full server from this module's handlers; see the identity
// adapter's test for why the rest is a nil interface one level deeper.
type all struct {
	*httpapi.Handlers
	others
}

type others struct{ api.StrictServerInterface }

type client struct {
	// texts are what the search finds outside messages.
	texts   []search.Texts
	t       *testing.T
	handler http.Handler
	as      uuid.UUID
	// role is the caller's role; a member when empty.
	role identity.Role
}

// newClient serves the chat operations; the caller is whoever c.as names,
// put into the context as the identity middleware would.
func newClient(t *testing.T, accounts interface {
	chat.Accounts
	statistics.Members
}) *client {
	store := chattest.NewStore()
	service := chat.NewService(store, accounts, membackend.New())
	live := presence.New(service, store, presence.WithLive(presencetest.NewLive(time.Now), &presencetest.Publisher{}))
	service.SetPresence(live)
	searches := search.New(service, store)
	searches.SetWorkspaceSearch(wordsOnly{searches})
	problem := func(w http.ResponseWriter, _ *http.Request, err error) {
		status, ok := httpapi.Status(err)
		if !ok {
			status = http.StatusInternalServerError
		}
		apitest.Error(w, err, status)
	}
	parts := httpapi.Parts{
		Presence: live, Search: searches, Reactions: reactions.New(service, store), Files: files.New(service, store),
		Statistics: statistics.New(service, store, accounts), Organizing: organizing.New(service, store), Sidebar: sidebar.New(service, store),
		Reading: reading.New(service, store), Forms: forms.New(service, store), Channels: channels.New(service, store),
		GroupLinks: grouplinks.New(service, store), Labels: labels.New(service, store), History: history.New(service, store), Changes: changes.New(service, store),
		Messages: messages.New(service, store), Answers: answers.New(service, store, files.New(service, store)),
		Polls: polls.New(service, store),
	}
	strict := api.NewStrictHandlerWithOptions(all{Handlers: httpapi.NewHandlers(service, parts)}, nil,
		api.StrictHTTPServerOptions{ResponseErrorHandlerFunc: problem, RequestErrorHandlerFunc: problem})
	routes := apitest.Routes(t, strict)
	c := &client{t: t}
	searches.SetTexts(func() []search.Texts { return c.texts })
	c.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := identity.WithPrincipal(r.Context(), identity.Principal{UserID: c.as, Role: cmp.Or(c.role, identity.RoleMember)})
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
