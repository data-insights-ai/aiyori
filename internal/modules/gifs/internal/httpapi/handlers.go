// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the gifs module's operations (api/modules/gifs.yaml).
package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/gifs"
)

// gifPolicy keeps a passed-on GIF from running anything, should a
// browser open it as a document.
const gifPolicy = "default-src 'none'; sandbox"

// Handlers answer the gifs fragment's operations (api.GifsOperations).
type Handlers struct{ service *gifs.Service }

// NewHandlers answers through service.
func NewHandlers(service *gifs.Service) *Handlers { return &Handlers{service} }

var _ api.GifsOperations = (*Handlers)(nil)

// Status maps the module's errors to an HTTP status.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, gifs.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, gifs.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, gifs.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, gifs.ErrBusy):
		return http.StatusTooManyRequests, true
	case errors.Is(err, gifs.ErrUnavailable):
		return http.StatusBadGateway, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: it names a
// field.
func Detail(err error) bool { return errors.Is(err, gifs.ErrInvalidInput) }

// GetGifSettings implements api.GifsOperations.
func (h *Handlers) GetGifSettings(ctx context.Context, _ api.GetGifSettingsRequestObject) (api.GetGifSettingsResponseObject, error) {
	s, err := h.service.Settings(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetGifSettings200JSONResponse(toGifSettings(s)), nil
}

// UpdateGifSettings implements api.GifsOperations.
func (h *Handlers) UpdateGifSettings(ctx context.Context, r api.UpdateGifSettingsRequestObject) (api.UpdateGifSettingsResponseObject, error) {
	s, err := h.service.Update(ctx, gifs.Change{
		Enabled: r.Body.Enabled, Provider: (*string)(r.Body.Provider), Key: r.Body.Key,
	})
	if err != nil {
		return nil, err
	}
	return api.UpdateGifSettings200JSONResponse(toGifSettings(s)), nil
}

// SearchGifs implements api.GifsOperations.
func (h *Handlers) SearchGifs(ctx context.Context, r api.SearchGifsRequestObject) (api.SearchGifsResponseObject, error) {
	found, err := h.service.Search(ctx, r.Params.Q)
	if err != nil {
		return nil, err
	}
	out := api.SearchGifs200JSONResponse{Items: make([]api.Gif, len(found))}
	for i, g := range found {
		out.Items[i] = api.Gif{Id: g.ID, Title: g.Title, Width: g.Width, Height: g.Height, Markdown: gifs.Markdown(g)}
	}
	return out, nil
}

// GetGifImage implements api.GifsOperations: the provider's GIF,
// which the egress client checked to be one, passed on.
func (h *Handlers) GetGifImage(ctx context.Context, r api.GetGifImageRequestObject) (api.GetGifImageResponseObject, error) {
	f, err := h.service.Image(ctx, r.GifId, r.Params.Still != nil && *r.Params.Still)
	if err != nil {
		return nil, err
	}
	return api.GetGifImage200ImagegifResponse{
		Body:          abortOnError{f.Body},
		ContentLength: f.Length, // 0 sends none

		Headers: api.GetGifImage200ResponseHeaders{
			XContentTypeOptions: "nosniff", ContentSecurityPolicy: gifPolicy,
			// A GIF of the provider does not change; only the reader's browser keeps it.
			CacheControl: "private, max-age=604800",
		},
	}, nil
}

// abortOnError ends the response broken when the image fails part way,
// such as one over the egress cap: written on as an error, the 200 would
// end complete and the reader's browser would keep a cut GIF.
type abortOnError struct{ io.ReadCloser }

func (a abortOnError) Read(p []byte) (int, error) {
	n, err := a.ReadCloser.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		panic(http.ErrAbortHandler)
	}
	return n, err
}

func toGifSettings(s gifs.Settings) api.GifSettings {
	return api.GifSettings{Enabled: s.Enabled, Provider: api.GifProvider(s.Provider), KeySet: s.KeySet}
}
