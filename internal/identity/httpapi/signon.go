// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// exchangeKey carries the request and response of a sign-on operation: the
// flow sets and reads its browser binding cookie itself (docs/explanation/sign-on.md).
type exchangeKey struct{}

// exchange is the identity.Browser of a sign-on step; the oidc adapter
// reads it through these two methods.
type exchange struct {
	w http.ResponseWriter
	r *http.Request
}

// ResponseWriter is the response of the sign-on step.
func (e exchange) ResponseWriter() http.ResponseWriter { return e.w }

// Request is the request of the sign-on step.
func (e exchange) Request() *http.Request { return e.r }

// Exchange is the strict middleware that hands the sign-on operations
// their request and response writer.
func Exchange() api.StrictMiddlewareFunc {
	return func(next api.StrictHandlerFunc, operationID string) api.StrictHandlerFunc {
		switch operationID {
		case "StartSignOn", "FinishSignOn", "FinishSamlSignOn", "LinkSignOn", "LogoutSignOnSessions":
		default:
			return next
		}
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
			return next(context.WithValue(ctx, exchangeKey{}, exchange{w: w, r: r}), w, r, request)
		}
	}
}

func exchangeFrom(ctx context.Context) (exchange, error) {
	e, ok := ctx.Value(exchangeKey{}).(exchange)
	if !ok {
		return exchange{}, errors.New("identity/httpapi: sign-on without its exchange")
	}
	e.r = e.r.WithContext(ctx)
	return e, nil
}

// GetInviteOptions implements api.StrictServerInterface.
func (h *Handlers) GetInviteOptions(ctx context.Context, r api.GetInviteOptionsRequestObject) (api.GetInviteOptionsResponseObject, error) {
	options, err := h.parts.SignOn.InviteSignOnOf(ctx, r.Body.Token)
	if err != nil {
		return nil, err
	}
	buttons := make([]api.SignOnButton, len(options.Providers))
	for i, p := range options.Providers {
		buttons[i] = api.SignOnButton{Id: types.UUID(p.ID), Name: p.Name}
	}
	return api.GetInviteOptions200JSONResponse{Providers: buttons, Passkey: options.Passkey}, nil
}

// GetSignOnOptions implements api.StrictServerInterface.
func (h *Handlers) GetSignOnOptions(ctx context.Context, _ api.GetSignOnOptionsRequestObject) (api.GetSignOnOptionsResponseObject, error) {
	options, err := h.parts.SignOn.PublicSignOn(ctx)
	if err != nil {
		return nil, err
	}
	buttons := make([]api.SignOnButton, len(options.Providers))
	for i, p := range options.Providers {
		buttons[i] = api.SignOnButton{Id: types.UUID(p.ID), Name: p.Name}
	}
	return api.GetSignOnOptions200JSONResponse{Providers: buttons, SsoOnly: options.SSOOnly, Demo: demoFlag(options.Demo)}, nil
}

func (h *Handlers) toProvider(p signon.SignOnProvider) api.SignOnProvider {
	// A SAML provider's answers come back to its ACS.
	redirect := h.parts.SignOn.SignOnRedirectURL(p.ID)
	if p.Kind == signon.KindSAML {
		redirect = h.parts.SignOn.SAMLACSURL(p.ID)
	}
	return api.SignOnProvider{
		Id: types.UUID(p.ID), Kind: api.SignOnProviderKind(p.Kind), Name: p.Name, Issuer: p.Issuer, TenantId: tenantOf(p), ClientId: p.ClientID,
		HasSecret: p.HasSecret(), SignUpDomains: append([]string{}, p.SignUpDomains...),
		RedirectUrl: redirect, BackChannelLogoutUrl: h.parts.SignOn.SignOnLogoutURL(p.ID),
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, Saml: h.toSaml(p),
	}
}

// ListSignOnProviders implements api.StrictServerInterface.
func (h *Handlers) ListSignOnProviders(ctx context.Context, _ api.ListSignOnProvidersRequestObject) (api.ListSignOnProvidersResponseObject, error) {
	providers, err := h.parts.SignOn.SignOnProviders(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.SignOnProvider, len(providers))
	for i, p := range providers {
		items[i] = h.toProvider(p)
	}
	return api.ListSignOnProviders200JSONResponse{Items: items}, nil
}

// CreateSignOnProvider implements api.StrictServerInterface.
func (h *Handlers) CreateSignOnProvider(ctx context.Context, r api.CreateSignOnProviderRequestObject) (api.CreateSignOnProviderResponseObject, error) {
	p, err := h.parts.SignOn.CreateSignOnProvider(ctx, signon.SignOnProviderChange{
		Kind: kindOf(&r.Body.Kind), Name: &r.Body.Name, Issuer: r.Body.Issuer, TenantID: tenantIDOf(r.Body.TenantId), ClientID: r.Body.ClientId,
		ClientSecret: r.Body.ClientSecret, SignUpDomains: r.Body.SignUpDomains,
		VerifiesAddresses: r.Body.VerifiesAddresses,
	})
	if err != nil {
		return nil, err
	}
	return api.CreateSignOnProvider201JSONResponse(h.toProvider(p)), nil
}

// UpdateSignOnProvider implements api.StrictServerInterface.
func (h *Handlers) UpdateSignOnProvider(ctx context.Context, r api.UpdateSignOnProviderRequestObject) (api.UpdateSignOnProviderResponseObject, error) {
	p, err := h.parts.SignOn.UpdateSignOnProvider(ctx, uuid.UUID(r.ProviderId), signon.SignOnProviderChange{
		Kind: kindOf(r.Body.Kind), Name: r.Body.Name, Issuer: r.Body.Issuer, TenantID: tenantIDOf(r.Body.TenantId), ClientID: r.Body.ClientId,
		ClientSecret: r.Body.ClientSecret, SignUpDomains: r.Body.SignUpDomains,
		IdPMetadata: r.Body.IdpMetadata, IdPMetadataURL: r.Body.IdpMetadataUrl, VerifiesAddresses: r.Body.VerifiesAddresses,
	})
	if err != nil {
		return nil, err
	}
	return api.UpdateSignOnProvider200JSONResponse(h.toProvider(p)), nil
}

// DeleteSignOnProvider implements api.StrictServerInterface.
func (h *Handlers) DeleteSignOnProvider(ctx context.Context, r api.DeleteSignOnProviderRequestObject) (api.DeleteSignOnProviderResponseObject, error) {
	if err := h.parts.SignOn.DeleteSignOnProvider(ctx, uuid.UUID(r.ProviderId)); err != nil {
		return nil, err
	}
	return api.DeleteSignOnProvider204Response{}, nil
}

// GetSignOnProviderRemoval implements api.StrictServerInterface.
func (h *Handlers) GetSignOnProviderRemoval(
	ctx context.Context, r api.GetSignOnProviderRemovalRequestObject,
) (api.GetSignOnProviderRemovalResponseObject, error) {
	removal, err := h.parts.SignOn.SignOnProviderRemoval(ctx, uuid.UUID(r.ProviderId))
	if err != nil {
		return nil, err
	}
	return api.GetSignOnProviderRemoval200JSONResponse{Links: removal.Links, PeopleWithoutWayIn: removal.PeopleWithoutWayIn}, nil
}

// StartSignOn implements api.StrictServerInterface.
func (h *Handlers) StartSignOn(ctx context.Context, r api.StartSignOnRequestObject) (api.StartSignOnResponseObject, error) {
	e, err := exchangeFrom(ctx)
	if err != nil {
		return nil, err
	}
	var start signon.SignOnStart
	if r.Body.InviteToken != nil {
		start.InviteToken = *r.Body.InviteToken
	}
	if r.Body.DisplayName != nil {
		start.DisplayName = *r.Body.DisplayName
	}
	if r.Body.RedirectTo != nil {
		start.RedirectTo = *r.Body.RedirectTo
	}
	start.Fresh = r.Body.Fresh != nil && *r.Body.Fresh
	target, err := h.parts.SignOn.StartSignOn(ctx, e, uuid.UUID(r.ProviderId), start)
	if err != nil {
		return nil, err
	}
	return api.StartSignOn200JSONResponse{Url: target}, nil
}

// LinkSignOn implements api.StrictServerInterface.
func (h *Handlers) LinkSignOn(ctx context.Context, r api.LinkSignOnRequestObject) (api.LinkSignOnResponseObject, error) {
	e, err := exchangeFrom(ctx)
	if err != nil {
		return nil, err
	}
	target, err := h.parts.SignOn.StartSignOnLink(ctx, e, uuid.UUID(r.Body.ProviderId))
	if err != nil {
		return nil, err
	}
	return api.LinkSignOn200JSONResponse{Url: target}, nil
}

// FinishSignOn implements api.StrictServerInterface. It always sends the
// browser on: a navigation from the provider cannot show a problem.
func (h *Handlers) FinishSignOn(ctx context.Context, _ api.FinishSignOnRequestObject) (api.FinishSignOnResponseObject, error) {
	e, err := exchangeFrom(ctx)
	if err != nil {
		return nil, err
	}
	outcome, err := h.parts.SignOn.FinishSignOn(ctx, e, userAgent(ctx))
	return sendOn(e, outcome, err), nil
}

// sendOn is where a finished sign-on sends the browser: on, or back to
// the sign-in page (or the devices for a link) with the reason.
func sendOn(e exchange, outcome signon.SignOnOutcome, err error) api.FinishSignOn303Response {
	if err != nil {
		target := "/sign-in"
		if outcome.RedirectTo == signon.LinkReturn {
			target = signon.LinkReturn
		}
		return seeOther(target + "?signOn=" + url.QueryEscape(signon.SignOnReason(err)))
	}
	if outcome.SignedIn != nil {
		// Added, not set: the flow cleared its binding cookie on the same response.
		e.w.Header().Add("Set-Cookie", sessionCookie(*outcome.SignedIn).String())
	}
	if outcome.Linked {
		return seeOther(signon.LinkReturn + "?signOn=linked")
	}
	return seeOther(cmp.Or(outcome.RedirectTo, "/"))
}

func seeOther(location string) api.FinishSignOn303Response {
	return api.FinishSignOn303Response{Headers: api.FinishSignOn303ResponseHeaders{Location: location}}
}

// GetSignOnRules implements api.StrictServerInterface.
func (h *Handlers) GetSignOnRules(ctx context.Context, _ api.GetSignOnRulesRequestObject) (api.GetSignOnRulesResponseObject, error) {
	rules, err := h.parts.SignOn.SignOnRules(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetSignOnRules200JSONResponse(toRules(rules)), nil
}

// UpdateSignOnRules implements api.StrictServerInterface.
func (h *Handlers) UpdateSignOnRules(ctx context.Context, r api.UpdateSignOnRulesRequestObject) (api.UpdateSignOnRulesResponseObject, error) {
	rules, err := h.parts.SignOn.UpdateSignOnRules(ctx, identity.SignOnRules{SSOOnly: r.Body.SsoOnly})
	if err != nil {
		return nil, err
	}
	return api.UpdateSignOnRules200JSONResponse(toRules(rules)), nil
}

func toRules(r identity.SignOnRules) api.SignOnRules {
	return api.SignOnRules{SsoOnly: r.SSOOnly}
}

// ListMySignOnLinks implements api.StrictServerInterface.
func (h *Handlers) ListMySignOnLinks(ctx context.Context, _ api.ListMySignOnLinksRequestObject) (api.ListMySignOnLinksResponseObject, error) {
	links, err := h.parts.SignOn.SignOnLinks(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.SignOnLink, len(links))
	for i, l := range links {
		items[i] = api.SignOnLink{Id: types.UUID(l.ID), Issuer: l.Issuer, ProviderName: optional(l.ProviderName), CreatedAt: l.CreatedAt, LastUsedAt: l.LastUsedAt}
		if l.ProviderName != "" { // the provider is still configured
			id := types.UUID(l.ProviderID)
			items[i].ProviderId = &id
		}
	}
	return api.ListMySignOnLinks200JSONResponse{Items: items}, nil
}

// UnlinkSignOn implements api.StrictServerInterface.
func (h *Handlers) UnlinkSignOn(ctx context.Context, r api.UnlinkSignOnRequestObject) (api.UnlinkSignOnResponseObject, error) {
	if err := h.parts.SignOn.Unlink(ctx, uuid.UUID(r.LinkId)); err != nil {
		return nil, err
	}
	return api.UnlinkSignOn204Response{}, nil
}

// ErrTokenInQuery refuses a logout token in the query string: URLs end up
// in logs, so it is taken from the form body only.
var ErrTokenInQuery = errors.New("identity: the logout token belongs in the form body")

// LogoutSignOnSessions implements api.StrictServerInterface: a provider's
// back-channel logout, outside the session middleware (internal/app).
func (h *Handlers) LogoutSignOnSessions(ctx context.Context, r api.LogoutSignOnSessionsRequestObject) (api.LogoutSignOnSessionsResponseObject, error) {
	e, err := exchangeFrom(ctx)
	if err != nil {
		return nil, err
	}
	if e.r.URL.Query().Has("logout_token") {
		return nil, ErrTokenInQuery
	}
	err = h.parts.SignOn.LogoutByProvider(ctx, uuid.UUID(r.ProviderId), r.Body.LogoutToken)
	if busy, ok := errors.AsType[*identity.LogoutKeysBusyError](err); ok {
		// The provider retries then, as it must after rotating its key.
		return api.LogoutSignOnSessions503ApplicationProblemPlusJSONResponse{
			Body:    api.ProblemUnavailable.Problem(ctx, ""),
			Headers: api.LogoutSignOnSessions503ResponseHeaders{RetryAfter: int(max(busy.RetryAfter.Round(time.Second), time.Second) / time.Second)},
		}, nil
	}
	if err != nil {
		return nil, err
	}
	return api.LogoutSignOnSessions200Response{Headers: api.LogoutSignOnSessions200ResponseHeaders{CacheControl: "no-store"}}, nil
}

// demoFlag is the sign-in options' demo field: true in demo mode, left
// out otherwise.
func demoFlag(on bool) *bool {
	if !on {
		return nil
	}
	return &on
}

func kindOf(k *api.SignOnProviderKind) *signon.ProviderKind {
	if k == nil {
		return nil
	}
	kind := signon.ProviderKind(*k)
	return &kind
}

func tenantIDOf(id *types.UUID) *string {
	if id == nil {
		return nil
	}
	s := uuid.UUID(*id).String()
	return &s
}

func tenantOf(p signon.SignOnProvider) *types.UUID {
	if p.Kind != signon.KindEntra {
		return nil
	}
	id := types.UUID(p.TenantID)
	return &id
}
