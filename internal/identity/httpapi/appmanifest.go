// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
)

// The installed app's answers are public like the sign-in page. The
// manifest and the icon at a fixed URL (iOS's) are revalidated, so a new
// name or logo reaches the next launch; an icon at its version's URL never
// changes.
const (
	cachePublicRevalidate = "public, no-cache"
	cachePublicVersioned  = "public, max-age=31536000, immutable"
)

// fallbackIcons are Aiyori's own icons, files of the web image, which the
// manifest names while the workspace has no logo.
var fallbackIcons = map[pictures.AppIcon]string{
	pictures.IconAny192:      "/icons/icon-192.png",
	pictures.IconAny512:      "/icons/icon-512.png",
	pictures.IconMaskable192: "/icons/maskable-192.png",
	pictures.IconMaskable512: "/icons/maskable-512.png",
}

// GetAppManifest implements api.StrictServerInterface.
func (h *Handlers) GetAppManifest(ctx context.Context, r api.GetAppManifestRequestObject) (api.GetAppManifestResponseObject, error) {
	a, err := h.parts.Pictures.AppIdentity(ctx)
	if err != nil {
		return nil, err
	}
	manifest := toAppManifest(a)
	body, err := json.Marshal(manifest)
	if err != nil {
		return nil, fmt.Errorf("encode the manifest: %w", err)
	}
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	if etagMatches(r.Params.IfNoneMatch, etag) {
		return api.GetAppManifest304Response{Headers: api.GetAppManifest304ResponseHeaders{CacheControl: cachePublicRevalidate, ETag: etag}}, nil
	}
	return api.GetAppManifest200ApplicationManifestPlusJSONResponse{
		Body: manifest, Headers: api.GetAppManifest200ResponseHeaders{CacheControl: cachePublicRevalidate, ETag: etag},
	}, nil
}

// toAppManifest is the manifest web/vite/appShell.ts writes into the
// build for a site without the api, with the workspace's name and icons.
func toAppManifest(a pictures.AppIdentity) api.AppManifest {
	icon := func(name pictures.AppIcon, sizes api.AppManifestIconSizes, purpose api.AppManifestIconPurpose) api.AppManifestIcon {
		src := fallbackIcons[name]
		if a.IconVersion != "" {
			src = "/api/v1/workspace/app-icons/" + string(name) + "?v=" + a.IconVersion
		}
		return api.AppManifestIcon{Src: src, Sizes: sizes, Type: api.AppManifestIconTypeImagepng, Purpose: purpose}
	}
	return api.AppManifest{
		Id: "/", Name: a.Name, ShortName: a.ShortName, StartUrl: "/", Scope: "/",
		Display: api.AppManifestDisplayStandalone, BackgroundColor: pictures.AppGround, ThemeColor: pictures.AppGround,
		Icons: []api.AppManifestIcon{
			icon(pictures.IconAny192, api.AppManifestIconSizesN192x192, api.AppManifestIconPurposeAny),
			icon(pictures.IconAny512, api.AppManifestIconSizesN512x512, api.AppManifestIconPurposeAny),
			icon(pictures.IconMaskable192, api.AppManifestIconSizesN192x192, api.AppManifestIconPurposeMaskable),
			icon(pictures.IconMaskable512, api.AppManifestIconSizesN512x512, api.AppManifestIconPurposeMaskable),
		},
	}
}

// GetAppIcon implements api.StrictServerInterface.
func (h *Handlers) GetAppIcon(ctx context.Context, r api.GetAppIconRequestObject) (api.GetAppIconResponseObject, error) {
	f, err := h.parts.Pictures.AppIcon(ctx, pictures.AppIcon(r.Icon))
	if err != nil {
		return nil, err
	}
	etag := `"` + f.Version + `"`
	cache := cachePublicRevalidate
	if r.Params.V != nil && *r.Params.V == f.Version {
		cache = cachePublicVersioned
	}
	if etagMatches(r.Params.IfNoneMatch, etag) {
		return api.GetAppIcon304Response{Headers: api.GetAppIcon304ResponseHeaders{CacheControl: cache, ETag: etag}}, nil
	}
	return api.GetAppIcon200ImagepngResponse{
		Body: bytes.NewReader(f.PNG), ContentLength: int64(len(f.PNG)),
		Headers: api.GetAppIcon200ResponseHeaders{
			CacheControl: cache, ETag: etag, XContentTypeOptions: "nosniff", ContentSecurityPolicy: logoPolicy,
		},
	}, nil
}

// etagMatches reports whether an If-None-Match names etag, weak or strong.
func etagMatches(header *string, etag string) bool {
	if header == nil {
		return false
	}
	for tag := range strings.SplitSeq(*header, ",") {
		if tag = strings.TrimPrefix(strings.TrimSpace(tag), "W/"); tag == etag || tag == "*" {
			return true
		}
	}
	return false
}
