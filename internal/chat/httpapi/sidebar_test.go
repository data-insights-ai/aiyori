// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"testing"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

func TestASidebarIsReadAndReplacedOverHTTP(t *testing.T) {
	ada := uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true})
	c.as = ada
	channel := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "general", "kind": "public"}))

	first := decode[api.Sidebar](t, c.do(http.MethodGet, "/me/sidebar", nil))
	if len(first.Sections) != 3 || first.Sections[0].Kind != api.SidebarSectionKindFavorites || first.Sections[0].Id != nil || first.UpdatedAt != nil {
		t.Fatalf("a new sidebar %+v", first)
	}
	sections := append(first.Sections, api.SidebarSection{
		Kind: api.SidebarSectionKindCustom, Name: new("Work"), Sort: api.SidebarSectionSortRecent, ChannelIds: []types.UUID{channel.Id},
	})
	set := decode[api.Sidebar](t, c.do(http.MethodPut, "/me/sidebar", api.Sidebar{Sections: sections}))
	work := set.Sections[3]
	if work.Id == nil || *work.Name != "Work" || len(work.ChannelIds) != 1 || work.ChannelIds[0] != channel.Id {
		t.Errorf("the new section %+v", work)
	}
	got := decode[api.Sidebar](t, c.do(http.MethodGet, "/me/sidebar", nil))
	if *got.Sections[3].Id != *work.Id || got.UpdatedAt == nil || !got.UpdatedAt.Equal(*set.UpdatedAt) {
		t.Errorf("read back %+v at %v", got.Sections[3], got.UpdatedAt)
	}
	// Made on the default sidebar, read before the change above.
	if rec := c.do(http.MethodPut, "/me/sidebar", first); rec.Code != http.StatusConflict {
		t.Errorf("a change of an earlier version: %d %s", rec.Code, rec.Body)
	}
	if rec := c.do(http.MethodPut, "/me/sidebar", got); rec.Code != http.StatusOK {
		t.Errorf("a change of the current version: %d %s", rec.Code, rec.Body)
	}
	if rec := c.do(http.MethodPut, "/me/sidebar", api.Sidebar{Sections: first.Sections[1:]}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("without favorites: %d %s", rec.Code, rec.Body)
	}
}
