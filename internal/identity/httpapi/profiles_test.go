// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"image"
	"image/png"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// raw sends body as it is, as an upload does.
func (c *client) raw(method, path string, body []byte, header http.Header) *httptest.ResponseRecorder {
	c.t.Helper()
	req := httptest.NewRequestWithContext(c.t.Context(), method, "/api/v1"+path, bytes.NewReader(body))
	maps.Copy(req.Header, header)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Authorization", "Bearer "+c.bearer)
	rec := httptest.NewRecorder()
	c.handler.ServeHTTP(rec, req)
	return rec
}

func TestAProfileAndAvatarWorkWithAnAPIKey(t *testing.T) {
	c, service := newClient(t, identity.WithAvatars(membackend.New()))
	signUp(t, c, service)
	agent := c.withKey(identity.ScopeIdentityRead, identity.ScopeIdentityWrite)
	rec := agent.do(http.MethodPatch, "/me/profile", map[string]any{"title": "Founder", "timeZone": "Europe/Vienna"})
	p := decode[api.Profile](t, rec)
	if p.Title != "Founder" || p.TimeZone != "Europe/Vienna" || p.EmailVisible == nil || *p.EmailVisible ||
		p.TimeZoneHidden == nil || *p.TimeZoneHidden {
		t.Fatalf("profile %+v", p)
	}
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewGray(image.Rect(0, 0, 40, 30))); err != nil {
		t.Fatal(err)
	}
	rec = agent.raw(http.MethodPut, "/me/avatar", img.Bytes(), nil)
	p = decode[api.Profile](t, rec)
	if p.AvatarVersion == nil || p.AvatarSource == nil || *p.AvatarSource != api.ProfileAvatarSourceUpload {
		t.Fatalf("no uploaded avatar: %d %s", rec.Code, rec.Body)
	}
	path := "/users/" + p.Id.String() + "/avatar?size=32"
	rec = agent.raw(http.MethodGet, path+"&v="+*p.AvatarVersion, nil, nil)
	h := rec.Header()
	if rec.Code != http.StatusOK || h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" ||
		h.Get("Content-Security-Policy") == "" || h.Get("Cache-Control") != "private, max-age=31536000, immutable" {
		t.Fatalf("avatar: %d %v", rec.Code, h)
	}
	if got, err := png.DecodeConfig(rec.Body); err != nil || got.Width != 32 {
		t.Errorf("avatar image %+v, %v", got, err)
	}
	rec = agent.raw(http.MethodGet, path, nil, http.Header{"If-None-Match": {h.Get("ETag")}})
	if rec.Code != http.StatusNotModified || rec.Header().Get("Cache-Control") != "private, no-cache" {
		t.Errorf("revalidation: %d %v", rec.Code, rec.Header())
	}
	if rec := agent.raw(http.MethodPut, "/me/avatar", []byte("<svg xmlns='http://www.w3.org/2000/svg'/>"), nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("an SVG avatar: %d", rec.Code)
	}
	if rec := agent.raw(http.MethodDelete, "/me/avatar", nil, nil); rec.Code != http.StatusNoContent {
		t.Errorf("remove: %d %s", rec.Code, rec.Body)
	}
	if rec := agent.raw(http.MethodGet, path, nil, nil); rec.Code != http.StatusNotFound {
		t.Errorf("a removed avatar: %d", rec.Code)
	}
}

// Avatars stay cached for a year; signing out everywhere clears the cache
// as signing out does (TestSignUpUseAndEndASessionOverHTTP).
func TestSigningOutEverywhereClearsTheCache(t *testing.T) {
	c, service := newClient(t)
	signUp(t, c, service)
	if rec := c.do(http.MethodDelete, "/me/sessions", nil); rec.Code != http.StatusNoContent || rec.Header().Get("Clear-Site-Data") != `"cache"` {
		t.Errorf("sign out everywhere: %d %v", rec.Code, rec.Header())
	}
}

func TestDirectoryEntriesNameAccountsByIDWithAKey(t *testing.T) {
	c, service := newClient(t)
	signUp(t, c, service)
	me := decode[api.User](t, c.do(http.MethodGet, "/me", nil))
	reader := c.withKey(identity.ScopeIdentityRead)
	got := decode[api.DirectoryEntryList](t, reader.do(http.MethodGet, "/directory/entries?id="+me.Id.String(), nil))
	if len(got.Items) != 1 || got.Items[0].DisplayName != "Ada" || got.Items[0].Disabled != nil {
		t.Errorf("entries %+v", got.Items)
	}
	if rec := reader.do(http.MethodGet, "/directory/entries", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("no id: %d %s", rec.Code, rec.Body)
	}
}

func TestAnAdminChangesAPersonsNameOverHTTP(t *testing.T) {
	admin, service := newClient(t)
	signUp(t, admin, service)
	bob := &client{t: t, handler: admin.handler, invitations: admin.invitations}
	signUpAs(t, bob, service, "bob@example.org", identity.RoleMember, 2)
	me := decode[api.User](t, bob.do(http.MethodGet, "/me", nil))
	path := "/users/" + me.Id.String() + "/profile"
	change := map[string]any{"displayName": " Bob Builder ", "title": "Site lead"}
	if rec := bob.do(http.MethodPatch, path, change); rec.Code != http.StatusForbidden {
		t.Errorf("a member: %d %s", rec.Code, rec.Body)
	}
	if rec := admin.withKey(identity.ScopeIdentityRead, identity.ScopeIdentityWrite).do(http.MethodPatch, path, change); rec.Code != http.StatusForbidden {
		t.Errorf("an admin's key without admin scope: %d %s", rec.Code, rec.Body)
	}
	if rec := admin.do(http.MethodPatch, path, map[string]any{}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("an empty change: %d %s", rec.Code, rec.Body)
	}
	p := decode[api.Profile](t, admin.withKey(identity.ScopeIdentityAdminWrite).do(http.MethodPatch, path, change))
	if p.DisplayName != "Bob Builder" || p.Title != "Site lead" {
		t.Errorf("changed %+v", p)
	}
	if got := decode[api.User](t, bob.do(http.MethodGet, "/me", nil)); got.DisplayName != "Bob Builder" {
		t.Errorf("bob sees %+v", got)
	}
}
