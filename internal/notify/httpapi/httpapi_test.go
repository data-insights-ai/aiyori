// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/availability"
	"github.com/data-insights-ai/aiyori/internal/notify/fanout"
	"github.com/data-insights-ai/aiyori/internal/notify/httpapi"
	"github.com/data-insights-ai/aiyori/internal/notify/inbox"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// all is a full server from this module's handlers; the rest is a nil
// interface one level deeper, as in the other modules' adapter tests.
type all struct {
	*httpapi.Handlers
	others
}

type others struct{ api.StrictServerInterface }

type client struct {
	t       *testing.T
	handler http.Handler
	service *notify.Service
	store   *notifytest.Store
	talk    *notifytest.Conversations
	as      uuid.UUID
}

func newClient(t *testing.T) *client {
	c := &client{t: t, store: notifytest.NewStore(), talk: notifytest.NewConversations(), as: uuid.NewV7()}
	c.service = notify.NewService(c.store, c.talk)
	problem := func(w http.ResponseWriter, _ *http.Request, err error) {
		status, ok := httpapi.Status(err)
		if !ok {
			status = http.StatusInternalServerError
		}
		apitest.Error(w, err, status)
	}
	parts := httpapi.Parts{
		Inbox: inbox.New(c.service, c.store), Preferences: preferences.New(c.service, c.store), Availability: availability.New(c.service, c.store),
	}
	strict := api.NewStrictHandlerWithOptions(all{Handlers: httpapi.NewHandlers(parts)}, nil,
		api.StrictHTTPServerOptions{ResponseErrorHandlerFunc: problem, RequestErrorHandlerFunc: problem})
	routes := apitest.Routes(t, strict)
	c.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routes.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{UserID: c.as, Role: identity.RoleMember})))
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

func TestSettingsRoundTripThroughTheAPI(t *testing.T) {
	c := newClient(t)
	update := map[string]any{
		"level": "all", "keywords": []string{"Deploy"}, "timeZone": "Europe/Vienna",
		"schedule": map[string]any{"enabled": true, "days": []map[string]string{{"day": "monday", "start": "09:00", "end": "24:00"}}},
	}
	rec := c.do(http.MethodPut, "/me/notification-settings", update)
	got := decode[api.NotificationSettings](t, rec)
	if rec.Code != http.StatusOK || got.Level != api.NotificationLevelAll || got.Keywords[0] != "deploy" ||
		len(got.Schedule.Days) != 1 || got.Schedule.Days[0].End != "24:00" {
		t.Fatalf("update: %d %+v", rec.Code, got)
	}
	update["schedule"] = map[string]any{"enabled": true, "days": []map[string]string{{"day": "monday", "start": "09:00", "end": "08:00"}}}
	if rec := c.do(http.MethodPut, "/me/notification-settings", update); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("end before start: %d", rec.Code)
	}

	if rec := c.do(http.MethodPut, "/me/do-not-disturb", map[string]any{}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("neither minutes nor until: %d", rec.Code)
	}
	rec = c.do(http.MethodPut, "/me/do-not-disturb", map[string]any{"minutes": 30})
	if got := decode[api.NotificationSettings](t, rec); rec.Code != http.StatusOK || !got.DoNotDisturb.Active || got.DoNotDisturb.Until == nil {
		t.Fatalf("set dnd: %d %+v", rec.Code, got.DoNotDisturb)
	}
	rec = c.do(http.MethodGet, "/availability?userIds="+c.as.String(), nil)
	if got := decode[api.AvailabilityList](t, rec); rec.Code != http.StatusOK || len(got.Items) != 1 || !got.Items[0].DoNotDisturb {
		t.Errorf("availability: %d %+v", rec.Code, got)
	}
	rec = c.do(http.MethodDelete, "/me/do-not-disturb", nil)
	if got := decode[api.NotificationSettings](t, rec); rec.Code != http.StatusOK || got.DoNotDisturb.Reason != nil && *got.DoNotDisturb.Reason == "manual" {
		t.Errorf("end dnd: %d %+v", rec.Code, got.DoNotDisturb)
	}

	rec = c.do(http.MethodPut, "/me/appear-offline", nil)
	if got := decode[api.NotificationSettings](t, rec); rec.Code != http.StatusOK || !got.AppearOffline {
		t.Errorf("hide presence: %d %+v", rec.Code, got)
	}
	rec = c.do(http.MethodDelete, "/me/appear-offline", nil)
	if got := decode[api.NotificationSettings](t, rec); rec.Code != http.StatusOK || got.AppearOffline {
		t.Errorf("show presence: %d %+v", rec.Code, got)
	}
}

func TestChannelOverridesThroughTheAPI(t *testing.T) {
	c := newClient(t)
	channel := uuid.NewV7()
	if rec := c.do(http.MethodPut, "/channels/"+channel.String()+"/notification-settings", map[string]any{"muted": true}); rec.Code != http.StatusNotFound {
		t.Errorf("foreign conversation: %d", rec.Code)
	}
	c.talk.MembersOf[channel] = []uuid.UUID{c.as}
	rec := c.do(http.MethodPut, "/channels/"+channel.String()+"/notification-settings", map[string]any{"level": "nothing", "muted": false})
	if got := decode[api.ChannelNotificationSettings](t, rec); rec.Code != http.StatusOK || got.Level == nil || *got.Level != api.NotificationLevelNothing {
		t.Errorf("override: %d %+v", rec.Code, got)
	}
}

func TestNotificationsAndInboxThroughTheAPI(t *testing.T) {
	c := newClient(t)
	channel, bob := uuid.NewV7(), uuid.NewV7()
	r := notify.NewRequest()
	r.ChannelID, r.MessageID, r.ThreadRootID, r.ActorID = channel, uuid.NewV7(), uuid.NewV7(), bob
	c.talk.MembersOf[channel] = []uuid.UUID{c.as, bob}
	c.talk.Threads = []notify.Thread{{ChannelID: channel, RootID: r.ThreadRootID, Unread: 1}}
	r.Recipients = []notify.Recipient{{UserID: c.as, Source: notify.SourceMention}}
	payload, _ := r.Payload()
	if err := fanout.New(c.service, c.store).Deliver(t.Context(), r.Type(), payload); err != nil {
		t.Fatal(err)
	}
	rec := c.do(http.MethodGet, "/notifications?unread=true", nil)
	list := decode[api.NotificationList](t, rec)
	if rec.Code != http.StatusOK || len(list.Items) != 1 || list.UnreadCount != 1 || list.Items[0].Source != string(notify.SourceMention) {
		t.Fatalf("list: %d %+v", rec.Code, list)
	}
	in := decode[api.Inbox](t, c.do(http.MethodGet, "/inbox", nil))
	if len(in.Threads) != 1 || in.Threads[0].UnreadReplies != 1 || len(in.Mentions) != 1 || in.Channels == nil {
		t.Errorf("inbox: %+v", in)
	}
	if rec := c.do(http.MethodPost, "/notifications/"+uuid.NewV7().String()+"/read", nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown notification: %d", rec.Code)
	}
	if rec := c.do(http.MethodPost, "/notifications/"+list.Items[0].Id.String()+"/read", nil); rec.Code != http.StatusNoContent {
		t.Errorf("mark read: %d", rec.Code)
	}
	if rec := c.do(http.MethodPost, "/notifications/read", map[string]any{"channelId": channel}); rec.Code != http.StatusNoContent {
		t.Errorf("mark all read: %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/notifications?cursor=nope", nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("bad cursor: %d", rec.Code)
	}
}
