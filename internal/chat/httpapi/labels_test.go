// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

func TestLabelsOverHTTP(t *testing.T) {
	admin, ada := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, chattest.Accounts{admin: true, ada: true})
	c.as = ada
	rec := c.do(http.MethodPost, "/labels", map[string]string{"name": "customer"})
	if rec.Code != http.StatusForbidden {
		t.Errorf("a member creates a label: %d %s", rec.Code, rec.Body)
	}
	c.as, c.role = admin, identity.RoleAdmin
	rec = c.do(http.MethodPost, "/labels", map[string]string{"name": "customer"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	customer := decode[api.Label](t, rec)
	rec = c.do(http.MethodPost, "/labels", map[string]string{"name": "Customer"})
	if rec.Code != http.StatusConflict {
		t.Errorf("a name taken: %d %s", rec.Code, rec.Body)
	}
	rec = c.do(http.MethodPatch, "/labels/"+customer.Id.String(), map[string]string{"name": "client"})
	if rec.Code != http.StatusOK || decode[api.Label](t, rec).Name != "client" {
		t.Errorf("rename: %d %s", rec.Code, rec.Body)
	}

	c.as, c.role = ada, ""
	if rec := c.do(http.MethodGet, "/labels/"+customer.Id.String(), nil); rec.Code != http.StatusOK {
		t.Errorf("get: %d %s", rec.Code, rec.Body)
	}
	acme := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "acme", "kind": "public"}))
	c.do(http.MethodPost, "/channels", map[string]string{"name": "general", "kind": "public"})
	on := "/channels/" + acme.Id.String() + "/labels/" + customer.Id.String()
	if rec := c.do(http.MethodPut, on, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("put on: %d %s", rec.Code, rec.Body)
	}
	got := decode[api.LabelList](t, c.do(http.MethodGet, "/channels/"+acme.Id.String()+"/labels", nil))
	if len(got.Items) != 1 || got.Items[0].Name != "client" {
		t.Errorf("the channel's labels: %+v", got)
	}
	listed := decode[api.ChannelList](t, c.do(http.MethodGet, "/channel-directory?label="+customer.Id.String(), nil))
	if len(listed.Items) != 1 || listed.Items[0].Id != acme.Id {
		t.Errorf("listed by label: %+v", listed)
	}
	if rec := c.do(http.MethodDelete, on, nil); rec.Code != http.StatusNoContent {
		t.Errorf("take off: %d %s", rec.Code, rec.Body)
	}

	c.as, c.role = admin, identity.RoleAdmin
	if rec := c.do(http.MethodDelete, "/labels/"+customer.Id.String(), nil); rec.Code != http.StatusNoContent {
		t.Errorf("delete: %d %s", rec.Code, rec.Body)
	}
	if got := decode[api.LabelList](t, c.do(http.MethodGet, "/labels", nil)); len(got.Items) != 0 {
		t.Errorf("left: %+v", got)
	}
}
