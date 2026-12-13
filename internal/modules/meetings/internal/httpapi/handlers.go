// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the meetings module's operations
// (api/modules/meetings.yaml).
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/calls"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/connections"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/feeds"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/transcripts"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Handlers answer the meetings fragment's operations
// (api.MeetingsOperations).
type Handlers struct {
	apps        *meetings.Service
	feeds       *feeds.Service
	transcripts *transcripts.Service
	calls       *calls.Service
	conns       *connections.Service
}

// Parts are what the handlers answer through: the facade (the apps), the
// feeds, the transcripts, the calls and the people's connections.
type Parts struct {
	Apps        *meetings.Service
	Feeds       *feeds.Service
	Transcripts *transcripts.Service
	Calls       *calls.Service
	Connections *connections.Service
}

// NewHandlers answers through p.
func NewHandlers(p Parts) *Handlers {
	return &Handlers{
		apps: p.Apps, feeds: p.Feeds, transcripts: p.Transcripts, calls: p.Calls, conns: p.Connections,
	}
}

var _ api.MeetingsOperations = (*Handlers)(nil)

// Status maps the module's errors to an HTTP status.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, meetings.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, meetings.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, meetings.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, meetings.ErrConflict):
		return http.StatusConflict, true
	case errors.Is(err, meetings.ErrBadToken):
		return http.StatusUnauthorized, true
	case errors.Is(err, meetings.ErrUnavailable):
		return http.StatusBadGateway, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: it names a
// field, a clashing state or what the meeting tool did not do.
func Detail(err error) bool {
	return errors.Is(err, meetings.ErrInvalidInput) || errors.Is(err, meetings.ErrConflict) || errors.Is(err, meetings.ErrUnavailable)
}

// ListMeetingApps implements api.StrictServerInterface.
func (h *Handlers) ListMeetingApps(ctx context.Context, _ api.ListMeetingAppsRequestObject) (api.ListMeetingAppsResponseObject, error) {
	apps, err := h.apps.Apps(ctx)
	if err != nil {
		return nil, err
	}
	out := api.ListMeetingApps200JSONResponse{Items: make([]api.MeetingApp, len(apps))}
	for n, a := range apps {
		out.Items[n] = h.toMeetingApp(a)
	}
	return out, nil
}

// SetMeetingApp implements api.StrictServerInterface.
func (h *Handlers) SetMeetingApp(ctx context.Context, r api.SetMeetingAppRequestObject) (api.SetMeetingAppResponseObject, error) {
	a, err := h.apps.SetApp(ctx, meetings.Tool(r.Tool), meetings.AppInput{
		ClientID: r.Body.ClientId, ClientSecret: r.Body.ClientSecret, WebhookSecret: r.Body.WebhookSecret,
	})
	if err != nil {
		return nil, err
	}
	return api.SetMeetingApp200JSONResponse(h.toMeetingApp(a)), nil
}

// DeleteMeetingApp implements api.StrictServerInterface.
func (h *Handlers) DeleteMeetingApp(ctx context.Context, r api.DeleteMeetingAppRequestObject) (api.DeleteMeetingAppResponseObject, error) {
	if err := h.apps.DeleteApp(ctx, meetings.Tool(r.Tool)); err != nil {
		return nil, err
	}
	return api.DeleteMeetingApp204Response{}, nil
}

// GetMeetingCallSettings implements api.StrictServerInterface.
func (h *Handlers) GetMeetingCallSettings(ctx context.Context, r api.GetMeetingCallSettingsRequestObject) (api.GetMeetingCallSettingsResponseObject, error) {
	c, err := h.apps.CallSettingsOf(ctx, meetings.Tool(r.Tool))
	if err != nil {
		return nil, err
	}
	return api.GetMeetingCallSettings200JSONResponse(h.toCallSettings(c)), nil
}

// SetMeetingCallSettings implements api.StrictServerInterface.
func (h *Handlers) SetMeetingCallSettings(ctx context.Context, r api.SetMeetingCallSettingsRequestObject) (api.SetMeetingCallSettingsResponseObject, error) {
	c, err := h.apps.SetCallSettings(ctx, meetings.Tool(r.Tool), meetings.Push{
		Topic: maybe.Value(r.Body.PubsubTopic), Account: maybe.Value(r.Body.PushServiceAccount),
	})
	if err != nil {
		return nil, err
	}
	return api.SetMeetingCallSettings200JSONResponse(h.toCallSettings(c)), nil
}

// ListMeetingFeeds implements api.StrictServerInterface.
func (h *Handlers) ListMeetingFeeds(ctx context.Context, r api.ListMeetingFeedsRequestObject) (api.ListMeetingFeedsResponseObject, error) {
	feeds, err := h.feeds.Feeds(ctx, uuid.UUID(r.ChannelId))
	if err != nil {
		return nil, err
	}
	out := api.ListMeetingFeeds200JSONResponse{Items: make([]api.MeetingFeed, len(feeds))}
	for n, f := range feeds {
		out.Items[n] = toMeetingFeed(f)
	}
	return out, nil
}

// StartMeetingFeedSignIn implements api.StrictServerInterface.
func (h *Handlers) StartMeetingFeedSignIn(ctx context.Context, r api.StartMeetingFeedSignInRequestObject) (api.StartMeetingFeedSignInResponseObject, error) {
	target, err := h.feeds.StartSignIn(ctx, feeds.SignInStart{
		ChannelID: uuid.UUID(r.Body.ChannelId), Tool: meetings.Tool(r.Body.Tool), FeedSettings: settings(r.Body.AssistantId, r.Body.MeetingId),
	})
	if err != nil {
		return nil, err
	}
	return api.StartMeetingFeedSignIn200JSONResponse{Url: target}, nil
}

// FinishMeetingFeedSignIn implements api.StrictServerInterface.
func (h *Handlers) FinishMeetingFeedSignIn(ctx context.Context, r api.FinishMeetingFeedSignInRequestObject) (api.FinishMeetingFeedSignInResponseObject, error) {
	f, err := h.feeds.FinishSignIn(ctx, answerOf(*r.Body))
	if err != nil {
		return nil, err
	}
	return api.FinishMeetingFeedSignIn201JSONResponse(toMeetingFeed(f)), nil
}

// answerOf is the tool's answer as the web app's page brought it: the
// state, the code or an error, and the issuer the tool named, which the
// sign-in checks (RFC 9207).
func answerOf(b api.MeetingSignInAnswer) feeds.SignInAnswer {
	return feeds.SignInAnswer{State: b.State, Code: maybe.Value(b.Code), Iss: maybe.Value(b.Iss), Error: maybe.Value(b.Error)}
}

// UpdateMeetingFeed implements api.StrictServerInterface.
func (h *Handlers) UpdateMeetingFeed(ctx context.Context, r api.UpdateMeetingFeedRequestObject) (api.UpdateMeetingFeedResponseObject, error) {
	f, err := h.feeds.UpdateFeed(ctx, uuid.UUID(r.FeedId), settings(r.Body.AssistantId, r.Body.MeetingId))
	if err != nil {
		return nil, err
	}
	return api.UpdateMeetingFeed200JSONResponse(toMeetingFeed(f)), nil
}

// DeleteMeetingFeed implements api.StrictServerInterface.
func (h *Handlers) DeleteMeetingFeed(ctx context.Context, r api.DeleteMeetingFeedRequestObject) (api.DeleteMeetingFeedResponseObject, error) {
	if err := h.feeds.DeleteFeed(ctx, uuid.UUID(r.FeedId)); err != nil {
		return nil, err
	}
	return api.DeleteMeetingFeed204Response{}, nil
}

// ListMeetingImports implements api.StrictServerInterface.
func (h *Handlers) ListMeetingImports(ctx context.Context, r api.ListMeetingImportsRequestObject) (api.ListMeetingImportsResponseObject, error) {
	before, err := paging.Cursor(r.Params.Cursor, meetings.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	page, err := h.transcripts.Imports(ctx, uuid.UUID(r.FeedId), before, limit(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	out := api.ListMeetingImports200JSONResponse{Items: make([]api.MeetingImport, len(page.Items))}
	for n, i := range page.Items {
		out.Items[n] = toMeetingImport(i)
	}
	if page.Next != (uuid.UUID{}) {
		out.NextCursor = new(page.Next.String())
	}
	return out, nil
}

// ImportMeetingTranscript implements api.StrictServerInterface.
func (h *Handlers) ImportMeetingTranscript(ctx context.Context, r api.ImportMeetingTranscriptRequestObject) (api.ImportMeetingTranscriptResponseObject, error) {
	i, err := h.transcripts.ImportMeeting(ctx, uuid.UUID(r.FeedId), r.Body.MeetingId)
	if err != nil {
		return nil, err
	}
	return api.ImportMeetingTranscript202JSONResponse(toMeetingImport(i)), nil
}

func settings(assistant *types.UUID, meeting *string) meetings.FeedSettings {
	var s meetings.FeedSettings
	if assistant != nil {
		s.AssistantID = uuid.UUID(*assistant)
	}
	if meeting != nil {
		s.MeetingID = *meeting
	}
	return s
}

func (h *Handlers) toMeetingApp(a meetings.App) api.MeetingApp {
	return api.MeetingApp{
		Tool: api.MeetingAppTool(a.Tool), ClientId: a.ClientID, RedirectUrl: h.apps.RedirectURL(), EventUrl: h.apps.EventURL(a.Tool),
		UpdatedBy: types.UUID(a.UpdatedBy), UpdatedAt: a.UpdatedAt,
	}
}

func (h *Handlers) toCallSettings(c meetings.CallSettings) api.MeetingCallSettings {
	out := api.MeetingCallSettings{
		Tool: api.MeetingCallToolName(c.Tool), EventUrl: h.apps.EventURL(c.Tool),
		PubsubTopic: maybe.Of(c.Push.Topic), PushServiceAccount: maybe.Of(c.Push.Account),
	}
	if c.UpdatedBy != (uuid.UUID{}) {
		out.UpdatedBy, out.UpdatedAt = new(types.UUID(c.UpdatedBy)), new(c.UpdatedAt)
	}
	return out
}

func toMeetingFeed(f meetings.Feed) api.MeetingFeed {
	out := api.MeetingFeed{
		Id: types.UUID(f.ID), ChannelId: types.UUID(f.ChannelID), Tool: api.MeetingToolName(f.Tool), AccountId: types.UUID(f.AccountID),
		MeetingId: maybe.Of(f.MeetingID), ConnectedBy: types.UUID(f.CreatedBy), ConnectedAt: f.CreatedAt,
	}
	if f.AssistantID != (uuid.UUID{}) {
		out.AssistantId = new(types.UUID(f.AssistantID))
	}
	if f.RefusedAt != nil {
		out.RefusedAt = new(f.RefusedAt.UTC())
	}
	return out
}

func toMeetingImport(i meetings.Import) api.MeetingImport {
	out := api.MeetingImport{
		Id: types.UUID(i.ID), FeedId: types.UUID(i.FeedID), MeetingId: i.MeetingID, Status: api.MeetingImportStatus(i.Status),
		Attempts: i.Attempts, Error: maybe.Of(i.Error), NextAttemptAt: i.NextAttemptAt, CreatedAt: i.CreatedAt, UpdatedAt: i.UpdatedAt,
	}
	if i.MessageID != (uuid.UUID{}) && i.Status == meetings.ImportImported {
		out.MessageId = new(types.UUID(i.MessageID))
	}
	return out
}

func limit(l *int) int {
	if l == nil {
		return 0
	}
	return *l
}
