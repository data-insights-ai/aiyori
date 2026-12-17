// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"bytes"
	"cmp"
	"context"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/settings"
)

// logoPolicy keeps the logo from running anything, should a browser open
// it as a document; the bytes are a PNG the service encoded.
const logoPolicy = "default-src 'none'; sandbox"

// GetWorkspace implements api.StrictServerInterface: only the public part.
func (h *Handlers) GetWorkspace(ctx context.Context, _ api.GetWorkspaceRequestObject) (api.GetWorkspaceResponseObject, error) {
	w, err := h.service.Workspace(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetWorkspace200JSONResponse(toWorkspace(w)), nil
}

// GetWorkspaceSettings implements api.StrictServerInterface.
func (h *Handlers) GetWorkspaceSettings(ctx context.Context, _ api.GetWorkspaceSettingsRequestObject) (api.GetWorkspaceSettingsResponseObject, error) {
	w, limits, err := h.service.WorkspaceSettings(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetWorkspaceSettings200JSONResponse(toSettings(w, limits)), nil
}

// UpdateWorkspaceSettings implements api.StrictServerInterface.
func (h *Handlers) UpdateWorkspaceSettings(ctx context.Context, r api.UpdateWorkspaceSettingsRequestObject) (api.UpdateWorkspaceSettingsResponseObject, error) {
	b := r.Body
	w, err := h.parts.Settings.UpdateWorkspace(ctx, settings.Change{
		Name: b.Name, DefaultLanguage: (*string)(b.DefaultLanguage), TimeZone: b.TimeZone,
		ChannelCreation: (*identity.Who)(b.ChannelCreation), GroupCreation: (*identity.Who)(b.GroupCreation), Invitations: (*identity.Who)(b.Invitations),
		EmojiCreation: (*identity.Who)(b.EmojiCreation), ServiceAccountCreation: (*identity.Who)(b.ServiceAccountCreation),
		NotifyAllMembers:  b.NotifyAllMembers,
		EditWindowMinutes: b.EditWindowMinutes, DeleteWindowMinutes: b.DeleteWindowMinutes,
		MaxUploadSize: b.MaxUploadSize, MaxAttachments: b.MaxAttachmentsPerMessage, LinkPreviews: b.LinkPreviews,
		EncryptedChannels: b.EncryptedChannels,
		MCPOAuth:          (*identity.MCPOAuth)(b.McpOAuth), MCPOAuthHosts: b.McpOAuthHosts, MCPOwnerReading: b.McpOwnerReading,
		DefaultAutonomy: (*identity.Autonomy)(b.DefaultAutonomy), AutonomyHeld: b.AutonomyHeld,
		PollOptions: b.PollOptions, PollCreation: (*identity.Who)(b.PollCreation),
	})
	if err != nil {
		return nil, err
	}
	_, limits, err := h.service.WorkspaceSettings(ctx)
	if err != nil {
		return nil, err
	}
	return api.UpdateWorkspaceSettings200JSONResponse(toSettings(w, limits)), nil
}

// GetWorkspaceLogo implements api.StrictServerInterface.
func (h *Handlers) GetWorkspaceLogo(ctx context.Context, _ api.GetWorkspaceLogoRequestObject) (api.GetWorkspaceLogoResponseObject, error) {
	logo, err := h.parts.Pictures.WorkspaceLogo(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetWorkspaceLogo200ImagepngResponse{
		Body: bytes.NewReader(logo.PNG), ContentLength: int64(len(logo.PNG)),
		Headers: api.GetWorkspaceLogo200ResponseHeaders{
			XContentTypeOptions: "nosniff", ContentSecurityPolicy: logoPolicy,
			// Public like the sign-in page; a new logo comes with a new ?v=.
			CacheControl: "public, max-age=86400",
		},
	}, nil
}

// SetWorkspaceLogo implements api.StrictServerInterface.
func (h *Handlers) SetWorkspaceLogo(ctx context.Context, r api.SetWorkspaceLogoRequestObject) (api.SetWorkspaceLogoResponseObject, error) {
	w, err := h.parts.Pictures.SetWorkspaceLogo(ctx, r.Body)
	if err != nil {
		return nil, err
	}
	return api.SetWorkspaceLogo200JSONResponse(toWorkspace(w)), nil
}

// DeleteWorkspaceLogo implements api.StrictServerInterface.
func (h *Handlers) DeleteWorkspaceLogo(ctx context.Context, _ api.DeleteWorkspaceLogoRequestObject) (api.DeleteWorkspaceLogoResponseObject, error) {
	if err := h.parts.Pictures.DeleteWorkspaceLogo(ctx); err != nil {
		return nil, err
	}
	return api.DeleteWorkspaceLogo204Response{}, nil
}

func toWorkspace(w identity.Workspace) api.Workspace {
	return api.Workspace{
		Name: w.Name, LogoUpdatedAt: w.LogoUpdatedAt, DefaultLanguage: api.WorkspaceLanguage(w.DefaultLanguage), TimeZone: w.TimeZone,
	}
}

func toSettings(w identity.Workspace, l identity.Limits) api.WorkspaceSettings {
	return api.WorkspaceSettings{
		Name: w.Name, LogoUpdatedAt: w.LogoUpdatedAt, DefaultLanguage: api.WorkspaceLanguage(w.DefaultLanguage), TimeZone: w.TimeZone,
		ChannelCreation: api.Who(w.ChannelCreation), GroupCreation: api.Who(w.GroupCreation), Invitations: api.Who(w.Invitations),
		EmojiCreation: api.Who(w.EmojiCreation), ServiceAccountCreation: api.Who(w.ServiceAccountCreation), NotifyAllMembers: w.NotifyAllMembers,
		EditWindowMinutes: w.EditWindowMinutes, DeleteWindowMinutes: w.DeleteWindowMinutes,
		MaxUploadSize: w.MaxUploadSize, MaxAttachmentsPerMessage: w.MaxAttachments, LinkPreviews: w.LinkPreviews,
		EncryptedChannels: w.EncryptedChannels,
		McpOAuth:          api.McpOAuth(w.MCPOAuth), McpOAuthHosts: nonNil(w.MCPOAuthHosts), McpOwnerReading: w.MCPOwnerReading,
		DefaultAutonomy: api.Autonomy(cmp.Or(w.DefaultAutonomy, identity.AutonomyAct)), AutonomyHeld: w.AutonomyHeld,
		PollOptions: w.PollOptions, PollCreation: api.Who(w.PollCreation),
		Limits: api.WorkspaceLimits{MaxUploadSize: l.MaxUploadSize, MaxAttachmentsPerMessage: l.MaxAttachments},
	}
}
