// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"bufio"
	"context"
	"net/http"
	"strings"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
)

// sniffLen is what HTTP's content sniffing reads (WHATWG MIME Sniffing).
const sniffLen = 512

// The answers of getAvatar. Its headers are those of an attachment's
// content (chat/httpapi), so a browser never runs or sniffs it. A URL
// naming the current version may be kept for good; the version changes
// with every upload. Readers can lose access, so no shared cache keeps it.
const (
	avatarPolicy    = "default-src 'none'; sandbox"
	cacheVersioned  = "private, max-age=31536000, immutable"
	cacheRevalidate = "private, no-cache"
)

// GetProfile implements api.StrictServerInterface.
func (h *Handlers) GetProfile(ctx context.Context, r api.GetProfileRequestObject) (api.GetProfileResponseObject, error) {
	p, err := h.parts.People.Profile(ctx, uuid.UUID(r.UserId))
	if err != nil {
		return nil, err
	}
	described, err := h.service.Describe(ctx, []identity.User{p.User})
	if err != nil {
		return nil, err
	}
	out := toProfile(ctx, p)
	out.Kind = api.Kind(described[p.ID].Party)
	return api.GetProfile200JSONResponse(out), nil
}

// UpdateMyProfile implements api.StrictServerInterface.
func (h *Handlers) UpdateMyProfile(ctx context.Context, r api.UpdateMyProfileRequestObject) (api.UpdateMyProfileResponseObject, error) {
	b := r.Body
	p, err := h.parts.People.UpdateProfile(ctx, people.ProfileChange{
		DisplayName: b.DisplayName, Title: b.Title, Pronouns: b.Pronouns, TimeZone: b.TimeZone, TimeZoneHidden: b.TimeZoneHidden,
		Phone: b.Phone, EmailVisible: b.EmailVisible,
	})
	if err != nil {
		return nil, err
	}
	return api.UpdateMyProfile200JSONResponse(toProfile(ctx, p)), nil
}

// UpdateUserProfile implements api.StrictServerInterface.
func (h *Handlers) UpdateUserProfile(ctx context.Context, r api.UpdateUserProfileRequestObject) (api.UpdateUserProfileResponseObject, error) {
	p, err := h.parts.People.UpdatePerson(ctx, uuid.UUID(r.UserId), people.AdminChange{DisplayName: r.Body.DisplayName, Title: r.Body.Title})
	if err != nil {
		return nil, err
	}
	return api.UpdateUserProfile200JSONResponse(toProfile(ctx, p)), nil
}

// SetMyAvatar implements api.StrictServerInterface. The type comes from
// the first bytes, never from the client's Content-Type.
func (h *Handlers) SetMyAvatar(ctx context.Context, r api.SetMyAvatarRequestObject) (api.SetMyAvatarResponseObject, error) {
	body := bufio.NewReaderSize(r.Body, sniffLen)
	head, _ := body.Peek(sniffLen) // a shorter file is all head; a read error surfaces in the upload
	p, err := h.parts.Pictures.SetAvatar(ctx, pictures.AvatarUpload{ContentType: http.DetectContentType(head), Body: body})
	if err != nil {
		return nil, err
	}
	return api.SetMyAvatar200JSONResponse(toProfile(ctx, p)), nil
}

// RemoveMyAvatar implements api.StrictServerInterface.
func (h *Handlers) RemoveMyAvatar(ctx context.Context, _ api.RemoveMyAvatarRequestObject) (api.RemoveMyAvatarResponseObject, error) {
	if err := h.parts.Pictures.RemoveAvatar(ctx); err != nil {
		return nil, err
	}
	return api.RemoveMyAvatar204Response{}, nil
}

// GetAvatar implements api.StrictServerInterface.
func (h *Handlers) GetAvatar(ctx context.Context, r api.GetAvatarRequestObject) (api.GetAvatarResponseObject, error) {
	size := api.GetAvatarParamsSizeN64
	if r.Params.Size != nil {
		size = *r.Params.Size
	}
	f, err := h.parts.Pictures.Avatar(ctx, uuid.UUID(r.UserId), int(size), knownVersion(r.Params.IfNoneMatch))
	if err != nil {
		return nil, err
	}
	etag := `"` + f.Version.String() + `"`
	cache := cacheRevalidate
	if r.Params.V != nil && *r.Params.V == f.Version.String() {
		cache = cacheVersioned
	}
	if f.Body == nil {
		return api.GetAvatar304Response{Headers: api.GetAvatar304ResponseHeaders{CacheControl: cache, ETag: etag}}, nil
	}
	return api.GetAvatar200ImagepngResponse{
		Body: f.Body,
		Headers: api.GetAvatar200ResponseHeaders{
			CacheControl: cache, ETag: etag, ContentDisposition: `inline; filename="avatar.png"`,
			XContentTypeOptions: "nosniff", ContentSecurityPolicy: avatarPolicy,
		},
	}, nil
}

// knownVersion is the first version an If-None-Match names, zero for none.
func knownVersion(header *string) uuid.UUID {
	if header == nil {
		return uuid.UUID{}
	}
	for tag := range strings.SplitSeq(*header, ",") {
		tag = strings.Trim(strings.TrimPrefix(strings.TrimSpace(tag), "W/"), `"`)
		if v, err := uuid.Parse(tag); err == nil {
			return v
		}
	}
	return uuid.UUID{}
}

// toProfile shows emailVisible and timeZoneHidden only to the account itself. ownerId is an
// assistant's owner, as on User; a service account's creator is no owner.
func toProfile(ctx context.Context, p identity.Person) api.Profile {
	out := api.Profile{
		Id: types.UUID(p.ID), Kind: api.Kind(identity.PartyOf(p.Kind)), DisplayName: p.DisplayName, Title: p.Title,
		Pronouns: p.Pronouns, TimeZone: p.TimeZone, Phone: p.Phone,
		Initials: optional(p.Initials), Addable: p.Addable, Directable: p.Directable, ManagedBy: optional(p.ManagedBy),
	}
	if p.TitleManaged {
		out.TitleManaged = new(true)
	}
	if p.Role == identity.RoleGuest {
		out.Guest = new(true)
	}
	if p.Email != "" {
		out.Email = new(types.Email(p.Email))
	}
	out.AvatarVersion = avatarVersion(p)
	if caller, err := identity.PrincipalFrom(ctx); err == nil && caller.UserID == p.ID {
		out.EmailVisible, out.TimeZoneHidden = new(p.EmailVisible), new(p.TimeZoneHidden)
		if out.AvatarVersion != nil {
			out.AvatarSource = new(avatarSources[p.AvatarSource])
		}
	}
	if p.OwnerID != nil {
		out.OwnerId = new(types.UUID(*p.OwnerID))
	}
	return out
}

// avatarSources name an avatar's source in the contract.
var avatarSources = map[identity.AvatarSource]api.ProfileAvatarSource{
	identity.AvatarUploaded: api.ProfileAvatarSourceUpload, identity.AvatarSignOn: api.ProfileAvatarSourceSignOn,
}

// avatarVersion is the version of a person's avatar, or nil when there is
// none to fetch: getAvatar serves an enabled account's only, so a disabled
// one shows its initials instead of asking for an image that fails.
func avatarVersion(p identity.Person) *string {
	if !p.HasAvatar() || p.Disabled {
		return nil
	}
	return new(p.Avatar.String())
}
