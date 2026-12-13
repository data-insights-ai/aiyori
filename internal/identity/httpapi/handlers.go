// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the identity operations of api/openapi.yaml. A
// handler only translates between HTTP and identity.Service; permissions
// are checked by the service.
package httpapi

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"slices"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/emergency"
	"github.com/data-insights-ai/aiyori/internal/identity/guests"
	"github.com/data-insights-ai/aiyori/internal/identity/hosts"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
	"github.com/data-insights-ai/aiyori/internal/identity/oauth"
	"github.com/data-insights-ai/aiyori/internal/identity/passkeys"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
	"github.com/data-insights-ai/aiyori/internal/identity/settings"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// CookieName is the session cookie. The __Host- prefix makes the browser
// refuse it unless it is Secure, has Path=/ and names no domain.
const CookieName = "__Host-aiyori_session"

// Handlers implements the identity part of api.StrictServerInterface.
type Handlers struct {
	service *identity.Service
	parts   Parts
	scopes  *Scopes
}

// Parts are the services of identity's parts (internal/identity/<part>)
// whose operations these handlers serve, and only those: never a part that
// checks no caller (parts_test.go).
type Parts struct {
	SignOn          *signon.Service
	Pictures        *pictures.Service
	ServiceAccounts *serviceaccounts.Service
	People          *people.Service
	Records         *records.Service
	Accounts        *accounts.Service
	Invitations     *invitations.Service
	Sessions        *sessions.Service
	Keys            *keys.Service
	Settings        *settings.Service
	Passkeys        *passkeys.Service
	Guests          *guests.Service
	Emergency       *emergency.Service
	Hosts           *hosts.Service
	OAuth           *oauth.Service
}

// NewHandlers returns the handlers for service and its parts; scopes lists
// what keys may carry.
func NewHandlers(service *identity.Service, parts Parts, scopes *Scopes) *Handlers {
	return &Handlers{service: service, parts: parts, scopes: scopes}
}

// BeginRegistration implements api.StrictServerInterface.
func (h *Handlers) BeginRegistration(ctx context.Context, r api.BeginRegistrationRequestObject) (api.BeginRegistrationResponseObject, error) {
	var name string
	if r.Body.DisplayName != nil {
		name = *r.Body.DisplayName
	}
	start, err := h.parts.Accounts.BeginRegistration(ctx, r.Body.Token, name, r.Body.PasskeyName)
	if err != nil {
		return nil, err
	}
	options, err := webAuthnJSON(start.Options)
	if err != nil {
		return nil, err
	}
	return api.BeginRegistration200JSONResponse{
		CeremonyId: start.CeremonyID, Options: options, Email: types.Email(start.Email), Existing: start.Existing,
	}, nil
}

// FinishRegistration implements api.StrictServerInterface.
func (h *Handlers) FinishRegistration(ctx context.Context, r api.FinishRegistrationRequestObject) (api.FinishRegistrationResponseObject, error) {
	answer, err := json.Marshal(r.Body.Credential)
	if err != nil {
		return nil, fmt.Errorf("%w: credential", identity.ErrInvalidInput)
	}
	signedIn, err := h.parts.Accounts.FinishRegistration(ctx, r.Body.CeremonyId, answer, userAgent(ctx))
	if err != nil {
		return nil, err
	}
	return api.FinishRegistration201JSONResponse{SignedInJSONResponse: signedInResponse(signedIn)}, nil
}

// BeginLogin implements api.StrictServerInterface.
func (h *Handlers) BeginLogin(ctx context.Context, r api.BeginLoginRequestObject) (api.BeginLoginResponseObject, error) {
	start, err := h.parts.Accounts.BeginLogin(ctx, r.Body != nil && r.Body.Confirm != nil && *r.Body.Confirm)
	if err != nil {
		return nil, err
	}
	options, err := webAuthnJSON(start.Options)
	if err != nil {
		return nil, err
	}
	return api.BeginLogin200JSONResponse{CeremonyId: start.CeremonyID, Options: options}, nil
}

// FinishLogin implements api.StrictServerInterface.
func (h *Handlers) FinishLogin(ctx context.Context, r api.FinishLoginRequestObject) (api.FinishLoginResponseObject, error) {
	answer, err := json.Marshal(r.Body.Credential)
	if err != nil {
		return nil, fmt.Errorf("%w: credential", identity.ErrInvalidInput)
	}
	signedIn, err := h.parts.Accounts.FinishLogin(ctx, r.Body.CeremonyId, answer, userAgent(ctx))
	if err != nil {
		return nil, err
	}
	return api.FinishLogin200JSONResponse{SignedInJSONResponse: signedInResponse(signedIn)}, nil
}

// Logout implements api.StrictServerInterface.
func (h *Handlers) Logout(ctx context.Context, _ api.LogoutRequestObject) (api.LogoutResponseObject, error) {
	if err := h.parts.Sessions.Logout(ctx); err != nil {
		return nil, err
	}
	return signedOut(), nil
}

// GetMe implements api.StrictServerInterface.
func (h *Handlers) GetMe(ctx context.Context, _ api.GetMeRequestObject) (api.GetMeResponseObject, error) {
	me, err := h.service.Me(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetMe200JSONResponse(toUser(me)), nil
}

// ListMySessions implements api.StrictServerInterface.
func (h *Handlers) ListMySessions(ctx context.Context, _ api.ListMySessionsRequestObject) (api.ListMySessionsResponseObject, error) {
	sessions, err := h.parts.Sessions.Sessions(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.Session, len(sessions))
	for i, s := range sessions {
		items[i] = api.Session{Id: types.UUID(s.ID), UserAgent: s.UserAgent, CreatedAt: s.CreatedAt, LastSeenAt: s.LastSeenAt, Current: s.Current}
	}
	return api.ListMySessions200JSONResponse{Items: items}, nil
}

// RevokeMySession implements api.StrictServerInterface.
func (h *Handlers) RevokeMySession(ctx context.Context, r api.RevokeMySessionRequestObject) (api.RevokeMySessionResponseObject, error) {
	if err := h.parts.Sessions.RevokeSession(ctx, uuid.UUID(r.SessionId)); err != nil {
		return nil, err
	}
	return api.RevokeMySession204Response{}, nil
}

// RevokeAllMySessions implements api.StrictServerInterface.
func (h *Handlers) RevokeAllMySessions(ctx context.Context, _ api.RevokeAllMySessionsRequestObject) (api.RevokeAllMySessionsResponseObject, error) {
	if err := h.parts.Sessions.RevokeAllSessions(ctx); err != nil {
		return nil, err
	}
	return signedOut(), nil
}

// ListUsers implements api.StrictServerInterface.
func (h *Handlers) ListUsers(ctx context.Context, r api.ListUsersRequestObject) (api.ListUsersResponseObject, error) {
	q := people.UserQuery{Text: maybe.Value(r.Params.Q), Cursor: maybe.Value(r.Params.Cursor)}
	if r.Params.Kind != nil {
		q.Kind = identity.Kind(*r.Params.Kind)
	}
	if r.Params.Role != nil {
		q.Role = identity.Role(*r.Params.Role)
	}
	if r.Params.Limit != nil {
		q.Limit = *r.Params.Limit
	}
	page, err := h.parts.People.Users(ctx, q)
	if err != nil {
		return nil, err
	}
	items := make([]api.User, len(page.Items))
	for i, u := range page.Items {
		items[i] = toUser(u)
	}
	out := api.ListUsers200JSONResponse{Items: items}
	if page.Next != "" {
		out.NextCursor = &page.Next
	}
	return out, nil
}

// DisableUser implements api.StrictServerInterface.
func (h *Handlers) DisableUser(ctx context.Context, r api.DisableUserRequestObject) (api.DisableUserResponseObject, error) {
	u, err := h.parts.Accounts.DisableUser(ctx, uuid.UUID(r.UserId))
	if err != nil {
		return nil, err
	}
	return api.DisableUser200JSONResponse(toUser(u)), nil
}

// EnableUser implements api.StrictServerInterface.
func (h *Handlers) EnableUser(ctx context.Context, r api.EnableUserRequestObject) (api.EnableUserResponseObject, error) {
	u, err := h.parts.Accounts.EnableUser(ctx, uuid.UUID(r.UserId))
	if err != nil {
		return nil, err
	}
	return api.EnableUser200JSONResponse(toUser(u)), nil
}

func toUser(u identity.User) api.User {
	var email *types.Email
	if u.Email != "" {
		e := types.Email(u.Email)
		email = &e
	}
	out := api.User{
		Id: types.UUID(u.ID), Kind: api.Kind(u.Kind), Email: email, DisplayName: u.DisplayName, Initials: optional(u.Initials),
		OwnerId: (*types.UUID)(u.OwnerID), Role: api.Role(u.Role), CreatedAt: u.CreatedAt, Disabled: u.Disabled, GuestUntil: u.GuestUntil,
		ManagedBy: optional(u.ManagedBy), ScimConnection: toConnectionRef(u.Provisions),
	}
	if email != nil {
		out.EmailConfirmed = new(u.EmailConfirmed)
	}
	if u.TitleManaged {
		out.TitleManaged = new(true)
	}
	return out
}

func toConnectionRef(p *identity.ProviderRef) *api.ScimConnectionRef {
	if p == nil {
		return nil
	}
	return &api.ScimConnectionRef{ProviderId: types.UUID(p.ID), ProviderName: p.Name}
}

func webAuthnJSON(raw []byte) (api.WebAuthnJSON, error) {
	var out api.WebAuthnJSON
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode passkey options: %w", err)
	}
	return out, nil
}

func signedInResponse(s identity.SignedIn) api.SignedInJSONResponse {
	return api.SignedInJSONResponse{Body: toUser(s.User), Headers: api.SignedInResponseHeaders{SetCookie: sessionCookie(s).String()}}
}

// sessionCookie holds a session, passkey or single sign-on alike.
func sessionCookie(s identity.SignedIn) *http.Cookie {
	return &http.Cookie{
		Name: CookieName, Value: s.Token, Path: "/", Secure: true, HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Expires: s.ExpiresAt.UTC(),
		MaxAge: int(time.Until(s.ExpiresAt).Seconds()),
	}
}

// clearedCookie removes the session cookie from the browser.
func clearedCookie() *http.Cookie {
	return &http.Cookie{Name: CookieName, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1}
}

// signedOut clears the cookie and the browser's cache: avatars are cached
// privately for a year, and the next person on this browser must not see them.
func signedOut() api.SignedOutResponse {
	return api.SignedOutResponse{Headers: api.SignedOutResponseHeaders{SetCookie: clearedCookie().String(), ClearSiteData: `"cache"`}}
}

// ListDirectory implements api.StrictServerInterface.
func (h *Handlers) ListDirectory(ctx context.Context, r api.ListDirectoryRequestObject) (api.ListDirectoryResponseObject, error) {
	var entries []identity.Person
	var err error
	if r.Params.Q != nil {
		limit := 0
		if r.Params.Limit != nil {
			limit = *r.Params.Limit
		}
		entries, err = h.parts.People.SearchDirectory(ctx, *r.Params.Q, limit)
	} else {
		entries, err = h.parts.People.Directory(ctx)
	}
	if err != nil {
		return nil, err
	}
	removed := []types.UUID{}
	if r.Params.Q == nil {
		if removed, err = h.removed(ctx, func(uuid.UUID) bool { return true }); err != nil {
			return nil, err
		}
	}
	return api.ListDirectory200JSONResponse{Items: directoryEntries(entries), Removed: removed}, nil
}

// GetDirectoryEntries implements api.StrictServerInterface.
func (h *Handlers) GetDirectoryEntries(ctx context.Context, r api.GetDirectoryEntriesRequestObject) (api.GetDirectoryEntriesResponseObject, error) {
	ids := uuids(r.Params.Id)
	entries, err := h.parts.People.DirectoryEntries(ctx, ids)
	if err != nil {
		return nil, err
	}
	removed, err := h.removed(ctx, func(id uuid.UUID) bool { return slices.Contains(ids, id) })
	if err != nil {
		return nil, err
	}
	return api.GetDirectoryEntries200JSONResponse{Items: directoryEntries(entries), Removed: removed}, nil
}

// removed are the deleted accounts that keep holds for.
func (h *Handlers) removed(ctx context.Context, keep func(uuid.UUID) bool) ([]types.UUID, error) {
	ids, err := h.parts.Records.RemovedAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := []types.UUID{}
	for _, id := range ids {
		if keep(id) {
			out = append(out, types.UUID(id))
		}
	}
	return out, nil
}

// directoryEntries are people as the directory shows them; disabled is
// set only for a disabled account.
func directoryEntries(entries []identity.Person) []api.DirectoryEntry {
	items := make([]api.DirectoryEntry, len(entries))
	for i, u := range entries {
		items[i] = api.DirectoryEntry{
			Id: types.UUID(u.ID), Kind: api.Kind(u.Kind), DisplayName: u.DisplayName, Initials: optional(u.Initials), Addable: u.Addable, Directable: u.Directable,
			OwnerId: (*types.UUID)(u.OwnerID),
			Title:   optional(u.Title),
		}
		items[i].AvatarVersion = avatarVersion(u)
		if u.Disabled {
			items[i].Disabled = new(true)
		}
		if u.Role == identity.RoleGuest {
			items[i].Guest = new(true)
		}
	}
	return items
}

// optional leaves an empty text out of a response.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// SignIns implements module.SignIns: a module's sign-in answers with the
// same cookie as identity's own.
type SignIns struct{}

// UserAgent implements module.SignIns.
func (SignIns) UserAgent(ctx context.Context) string { return userAgent(ctx) }

// SignedIn implements module.SignIns.
func (SignIns) SignedIn(s identity.SignedIn) api.SignedInJSONResponse { return signedInResponse(s) }

func uuids(in []types.UUID) []uuid.UUID {
	out := make([]uuid.UUID, len(in))
	for i, id := range in {
		out[i] = uuid.UUID(id)
	}
	return out
}
