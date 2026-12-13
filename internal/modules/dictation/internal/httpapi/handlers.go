// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the dictation module's operations
// (api/modules/dictation.yaml).
package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation"
)

// Handlers answer the dictation fragment's operations (api.DictationOperations).
type Handlers struct{ service *dictation.Service }

// NewHandlers answers through service.
func NewHandlers(service *dictation.Service) *Handlers { return &Handlers{service} }

var _ api.DictationOperations = (*Handlers)(nil)

// Status maps the module's errors to an HTTP status.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, dictation.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, dictation.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, dictation.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, dictation.ErrTooMany):
		return http.StatusTooManyRequests, true
	case errors.Is(err, dictation.ErrUnavailable):
		return http.StatusBadGateway, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: it names a
// field, or why a demo refuses.
func Detail(err error) bool {
	return errors.Is(err, dictation.ErrInvalidInput) || errors.Is(err, dictation.ErrForbidden)
}

// GetDictationSettings implements api.DictationOperations.
func (h *Handlers) GetDictationSettings(ctx context.Context, _ api.GetDictationSettingsRequestObject) (api.GetDictationSettingsResponseObject, error) {
	s, err := h.service.Settings(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetDictationSettings200JSONResponse(toSettings(s)), nil
}

// UpdateDictationSettings implements api.DictationOperations.
func (h *Handlers) UpdateDictationSettings(ctx context.Context, r api.UpdateDictationSettingsRequestObject) (api.UpdateDictationSettingsResponseObject, error) {
	s, err := h.service.Update(ctx, dictation.Change{
		Mode: (*dictation.Mode)(r.Body.Mode), BaseURL: r.Body.BaseUrl, Model: r.Body.Model, Key: r.Body.Key,
	})
	if err != nil {
		return nil, err
	}
	return api.UpdateDictationSettings200JSONResponse(toSettings(s)), nil
}

// TranscribeAudio implements api.DictationOperations: the recording read
// whole (the contract's limit bounds it already), then the service's text.
func (h *Handlers) TranscribeAudio(ctx context.Context, r api.TranscribeAudioRequestObject) (api.TranscribeAudioResponseObject, error) {
	audio, err := io.ReadAll(io.LimitReader(r.Body, dictation.MaxAudio+1))
	if err != nil {
		return nil, fmt.Errorf("read the recording: %w", err)
	}
	lang := ""
	if r.Params.Language != nil {
		lang = *r.Params.Language
	}
	text, err := h.service.Transcribe(ctx, audio, lang)
	if err != nil {
		return nil, err
	}
	return api.TranscribeAudio200JSONResponse{Text: text}, nil
}

// toSettings leaves out what only an admin reads.
func toSettings(s dictation.Settings) api.DictationSettings {
	out := api.DictationSettings{Mode: api.DictationMode(s.Mode), Host: s.Host}
	if s.Full {
		out.BaseUrl, out.Model, out.KeySet = &s.BaseURL, &s.Model, &s.KeySet
	}
	return out
}
