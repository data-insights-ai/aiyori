// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"encoding/json/v2"
	"image"
	"image/png"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// anonymousGet asks as a browser before sign-in does: no cookie, no key.
func anonymousGet(t *testing.T, handler http.Handler, path, ifNoneMatch string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// manifestOf reads a manifest as a browser does, member by member.
func manifestOf(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/manifest+json" {
		t.Fatalf("manifest: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func iconSources(t *testing.T, m map[string]any) []string {
	t.Helper()
	icons, ok := m["icons"].([]any)
	if !ok || len(icons) != 4 {
		t.Fatalf("icons %v", m["icons"])
	}
	var out []string
	for _, i := range icons {
		out = append(out, i.(map[string]any)["src"].(string))
	}
	return out
}

// Before sign-in the manifest shows the workspace's name and Aiyori's
// icons and nothing else of the workspace: what the sign-in page shows
// through getWorkspace anyway.
func TestTheManifestNamesTheWorkspaceBeforeSignIn(t *testing.T) {
	c, service := newClient(t)
	signUp(t, c, service)
	if rec := c.do(http.MethodPatch, "/workspace/settings", map[string]any{"name": "Data Insights GmbH"}); rec.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	rec := anonymousGet(t, c.handler, "/api/v1/workspace/app-manifest", "")
	m := manifestOf(t, rec)
	members := slices.Sorted(maps.Keys(m))
	want := []string{"background_color", "display", "icons", "id", "name", "scope", "short_name", "start_url", "theme_color"}
	if !slices.Equal(members, want) {
		t.Errorf("members %v, want only %v", members, want)
	}
	if m["name"] != "Data Insights GmbH" || m["short_name"] != "Data" || m["id"] != "/" || m["display"] != "standalone" || m["theme_color"] != "#f4efe3" {
		t.Errorf("manifest %v", m)
	}
	wantIcons := []string{"/icons/icon-192.png", "/icons/icon-512.png", "/icons/maskable-192.png", "/icons/maskable-512.png"}
	if got := iconSources(t, m); !slices.Equal(got, wantIcons) {
		t.Errorf("icons without a logo %v, want Aiyori's %v", got, wantIcons)
	}
	etag := rec.Header().Get("ETag")
	if rec.Header().Get("Cache-Control") != "public, no-cache" || etag == "" {
		t.Errorf("headers %v", rec.Header())
	}
	again := anonymousGet(t, c.handler, "/api/v1/workspace/app-manifest", etag)
	if again.Code != http.StatusNotModified || again.Header().Get("ETag") != etag {
		t.Errorf("revalidated: %d %v", again.Code, again.Header())
	}
	if rec := anonymousGet(t, c.handler, "/api/v1/workspace/app-icons/apple-touch-icon", ""); rec.Code != http.StatusNotFound {
		t.Errorf("an icon without a logo: %d", rec.Code)
	}
}

// With a logo the manifest names the icons made from it, under its
// version; at that URL an icon is cached for good, at the fixed one (iOS)
// it is revalidated.
func TestTheManifestsIconsComeFromTheLogo(t *testing.T) {
	c, service := newClient(t)
	signUp(t, c, service)
	before := anonymousGet(t, c.handler, "/api/v1/workspace/app-manifest", "").Header().Get("ETag")
	var upload bytes.Buffer
	if err := png.Encode(&upload, image.NewGray(image.Rect(0, 0, 300, 100))); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/api/v1/workspace/logo", &upload)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Origin", origin)
	req.AddCookie(c.cookie)
	set := httptest.NewRecorder()
	c.handler.ServeHTTP(set, req)
	if set.Code != http.StatusOK {
		t.Fatalf("set logo: %d %s", set.Code, set.Body)
	}
	rec := anonymousGet(t, c.handler, "/api/v1/workspace/app-manifest", before)
	if rec.Code != http.StatusOK {
		t.Fatalf("the manifest after a new logo: %d", rec.Code)
	}
	sizes := []int{192, 512, 192, 512}
	for i, src := range iconSources(t, manifestOf(t, rec)) {
		if !strings.HasPrefix(src, "/api/v1/workspace/app-icons/") || !strings.Contains(src, "?v=") {
			t.Fatalf("icon %s", src)
		}
		icon := anonymousGet(t, c.handler, src, "")
		h := icon.Header()
		if icon.Code != http.StatusOK || h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" ||
			!strings.Contains(h.Get("Content-Security-Policy"), "sandbox") || h.Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Errorf("%s: %d %v", src, icon.Code, h)
		}
		cfg, err := png.DecodeConfig(icon.Body)
		if err != nil || cfg.Width != sizes[i] || cfg.Height != sizes[i] {
			t.Errorf("%s: %+v, %v", src, cfg, err)
		}
	}
	touch := anonymousGet(t, c.handler, "/api/v1/workspace/app-icons/apple-touch-icon", "")
	etag := touch.Header().Get("ETag")
	if touch.Code != http.StatusOK || touch.Header().Get("Cache-Control") != "public, no-cache" || etag == "" {
		t.Errorf("iOS's icon: %d %v", touch.Code, touch.Header())
	}
	if cfg, err := png.DecodeConfig(touch.Body); err != nil || cfg.Width != 180 {
		t.Errorf("iOS's icon %+v, %v", cfg, err)
	}
	if again := anonymousGet(t, c.handler, "/api/v1/workspace/app-icons/apple-touch-icon", "W/"+etag); again.Code != http.StatusNotModified {
		t.Errorf("iOS's icon revalidated: %d", again.Code)
	}
	if rec := anonymousGet(t, c.handler, "/api/v1/workspace/app-icons/logo.svg", ""); rec.Code == http.StatusOK {
		t.Errorf("an icon the contract does not name: %d", rec.Code)
	}
}
