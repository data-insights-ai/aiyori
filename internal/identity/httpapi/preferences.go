// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
)

// GetMyPreferences implements api.StrictServerInterface.
func (h *Handlers) GetMyPreferences(ctx context.Context, _ api.GetMyPreferencesRequestObject) (api.GetMyPreferencesResponseObject, error) {
	p, err := h.parts.People.MyPreferences(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetMyPreferences200JSONResponse(toPreferences(p)), nil
}

// UpdateMyPreferences implements api.StrictServerInterface.
func (h *Handlers) UpdateMyPreferences(ctx context.Context, r api.UpdateMyPreferencesRequestObject) (api.UpdateMyPreferencesResponseObject, error) {
	b := r.Body
	p, err := h.parts.People.UpdateMyPreferences(ctx, people.PreferencesChange{
		Theme: text(b.Theme), Density: text(b.Density), Language: text(b.Language),
		TimeFormat: text(b.TimeFormat), SendKey: text(b.SendKey),
		LinkPreviews: b.LinkPreviews, UnreadSection: b.UnreadSection, JoinLeave: b.JoinLeave, PreviewMyLinks: b.PreviewMyLinks,
	})
	if err != nil {
		return nil, err
	}
	return api.UpdateMyPreferences200JSONResponse(toPreferences(p)), nil
}

func toPreferences(p identity.Preferences) api.Preferences {
	return api.Preferences{
		Theme: api.Theme(p.Theme), Density: api.Density(p.Density), Language: api.Language(p.Language),
		TimeFormat: api.TimeFormat(p.TimeFormat), SendKey: api.SendKey(p.SendKey),
		LinkPreviews: p.LinkPreviews, UnreadSection: p.UnreadSection, JoinLeave: p.JoinLeave, PreviewMyLinks: p.PreviewMyLinks,
	}
}

// text turns an optional enum of the contract into the service's string.
func text[T ~string](v *T) *string {
	if v == nil {
		return nil
	}
	return new(string(*v))
}
