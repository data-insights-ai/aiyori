// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

func TestPinsSavesStatusPresenceAndTypingOverHTTP(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true, bob: true})
	c.as = ada
	channel := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "general", "kind": "public"}))
	base := "/channels/" + channel.Id.String()
	m := decode[api.Message](t, c.do(http.MethodPost, base+"/messages", map[string]string{"markdown": "keep this"}))
	msg := "/messages/" + m.Id.String()

	for _, step := range []struct {
		method, path string
		body         any
		want         int
	}{
		{http.MethodPut, msg + "/pin", nil, http.StatusNoContent},
		{http.MethodPut, "/saved-messages/" + m.Id.String(), nil, http.StatusNoContent},
		{http.MethodPost, base + "/typing", map[string]any{}, http.StatusNoContent},
		{http.MethodPost, "/presence/activity", map[string]any{"visible": true}, http.StatusNoContent},
		{http.MethodPost, "/presence/activity", map[string]any{"visible": false}, http.StatusNoContent},
		{http.MethodPut, "/me/status", map[string]any{"emoji": "🚀", "text": "Shipping", "until": time.Now().Add(time.Hour)}, http.StatusOK},
		{http.MethodPut, "/me/status", map[string]any{"emoji": "", "text": ""}, http.StatusUnprocessableEntity},
	} {
		if rec := c.do(step.method, step.path, step.body); rec.Code != step.want {
			t.Errorf("%s %s: %d %s, want %d", step.method, step.path, rec.Code, rec.Body, step.want)
		}
	}
	if pins := decode[api.PinList](t, c.do(http.MethodGet, base+"/pins", nil)); len(pins.Items) != 1 || pins.Items[0].Message.Markdown != "keep this" {
		t.Errorf("pins %+v", pins)
	}
	if saved := decode[api.SavedMessageList](t, c.do(http.MethodGet, "/saved-messages", nil)); len(saved.Items) != 1 {
		t.Errorf("saved %+v", saved)
	}
	if p := onePresence(t, c, ada); p.State == nil || *p.State != api.PresenceStateOffline || p.Status == nil {
		t.Errorf("ada's own presence without a connection %+v", p)
	}

	c.as = bob
	// Bob shares no conversation with ada: her status, not her presence.
	if p := onePresence(t, c, ada); p.State != nil || p.Status == nil || p.Status.Text != "Shipping" {
		t.Errorf("bob sees ada as %+v", p)
	}
	if saved := decode[api.SavedMessageList](t, c.do(http.MethodGet, "/saved-messages", nil)); len(saved.Items) != 0 {
		t.Errorf("bob sees ada's saves %+v", saved)
	}
	if rec := c.do(http.MethodDelete, msg+"/pin", nil); rec.Code != http.StatusForbidden {
		t.Errorf("unpin by a reader: %d", rec.Code)
	}
	if rec := c.do(http.MethodPost, base+"/typing", map[string]any{}); rec.Code != http.StatusForbidden {
		t.Errorf("typing by a reader: %d", rec.Code)
	}

	c.as = ada
	for _, path := range []string{msg + "/pin", "/saved-messages/" + m.Id.String()} {
		if rec := c.do(http.MethodDelete, path, nil); rec.Code != http.StatusNoContent {
			t.Errorf("DELETE %s: %d", path, rec.Code)
		}
	}
	// The status was set a moment ago: one change per five seconds.
	if rec := c.do(http.MethodDelete, "/me/status", nil); rec.Code != http.StatusTooManyRequests {
		t.Errorf("a second status change at once: %d", rec.Code)
	}
}

// onePresence is the presence of id as c's caller sees it, which the
// list must hold exactly once.
func onePresence(t *testing.T, c *client, id uuid.UUID) api.Presence {
	t.Helper()
	p := decode[api.PresenceList](t, c.do(http.MethodGet, "/presence?userIds="+id.String(), nil))
	if len(p.Items) != 1 {
		t.Fatalf("presence of %s: %+v", id, p)
	}
	return p.Items[0]
}
