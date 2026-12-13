// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// toSaml is a saml provider's identity provider and service provider
// URLs; nil for the other kinds.
func (h *Handlers) toSaml(p signon.SignOnProvider) *api.SignOnSaml {
	if p.SAML == nil {
		return nil
	}
	expire := make([]time.Time, 0, len(p.SAML.Certificates))
	for _, der := range p.SAML.Certificates {
		if cert, err := x509.ParseCertificate(der); err == nil {
			expire = append(expire, cert.NotAfter)
		}
	}
	return &api.SignOnSaml{
		Enabled: p.Enabled(), SsoUrl: optional(p.SAML.SSOURL), IdpMetadataUrl: optional(p.SAML.MetadataURL), CertificatesExpire: expire,
		VerifiesAddresses: p.VerifiesAddresses, AcsUrl: h.parts.SignOn.SAMLACSURL(p.ID), MetadataUrl: p.ClientID,
	}
}

// FinishSamlSignOn implements api.StrictServerInterface: the identity
// provider's POST to the ACS. rho-kit's flow reads the form the generated
// code parsed; like FinishSignOn it sends the browser on, but for a
// provider that cannot answer here (404) and an address over its limit
// (429), which no sign-in started from.
func (h *Handlers) FinishSamlSignOn(ctx context.Context, r api.FinishSamlSignOnRequestObject) (api.FinishSamlSignOnResponseObject, error) {
	e, err := exchangeFrom(ctx)
	if err != nil {
		return nil, err
	}
	outcome, err := h.parts.SignOn.FinishSAMLSignOn(ctx, e, uuid.UUID(r.ProviderId), userAgent(ctx))
	if errors.Is(err, identity.ErrNotFound) || errors.Is(err, identity.ErrRateLimited) {
		return nil, err
	}
	to := sendOn(e, outcome, err)
	return api.FinishSamlSignOn303Response{Headers: api.FinishSamlSignOn303ResponseHeaders{Location: to.Headers.Location}}, nil
}

// GetSamlMetadata implements api.StrictServerInterface.
func (h *Handlers) GetSamlMetadata(ctx context.Context, r api.GetSamlMetadataRequestObject) (api.GetSamlMetadataResponseObject, error) {
	md, err := h.parts.SignOn.SAMLServiceMetadata(ctx, uuid.UUID(r.ProviderId))
	if err != nil {
		return nil, err
	}
	return api.GetSamlMetadata200ApplicationsamlmetadataXmlResponse{Body: bytes.NewReader(md), ContentLength: int64(len(md))}, nil
}
