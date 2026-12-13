// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/sidebar"
)

// GetMySidebar implements api.StrictServerInterface.
func (h *Handlers) GetMySidebar(ctx context.Context, _ api.GetMySidebarRequestObject) (api.GetMySidebarResponseObject, error) {
	sb, err := h.parts.Sidebar.MySidebar(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetMySidebar200JSONResponse(toSidebar(sb)), nil
}

// SetMySidebar implements api.StrictServerInterface.
func (h *Handlers) SetMySidebar(ctx context.Context, r api.SetMySidebarRequestObject) (api.SetMySidebarResponseObject, error) {
	sections := make([]sidebar.Section, len(r.Body.Sections))
	for i, x := range r.Body.Sections {
		sections[i] = sidebar.Section{
			Kind: sidebar.SectionKind(x.Kind), Collapsed: x.Collapsed, Sort: sidebar.SectionSort(x.Sort),
			ChannelIDs: make([]uuid.UUID, len(x.ChannelIds)),
		}
		if x.Id != nil {
			sections[i].ID = uuid.UUID(*x.Id)
		}
		if x.Name != nil {
			sections[i].Name = *x.Name
		}
		for j, id := range x.ChannelIds {
			sections[i].ChannelIDs[j] = uuid.UUID(id)
		}
	}
	sb, err := h.parts.Sidebar.SetMySidebar(ctx, sections, r.Body.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return api.SetMySidebar200JSONResponse(toSidebar(sb)), nil
}

func toSidebar(sb sidebar.Sidebar) api.Sidebar {
	out := api.Sidebar{Sections: make([]api.SidebarSection, len(sb.Sections))}
	if !sb.UpdatedAt.IsZero() {
		out.UpdatedAt = &sb.UpdatedAt
	}
	for i, x := range sb.Sections {
		sec := api.SidebarSection{
			Kind: api.SidebarSectionKind(x.Kind), Collapsed: x.Collapsed, Sort: api.SidebarSectionSort(x.Sort),
			ChannelIds: make([]types.UUID, len(x.ChannelIDs)),
		}
		if x.Kind == sidebar.SectionCustom {
			id, name := types.UUID(x.ID), x.Name
			sec.Id, sec.Name = &id, &name
		}
		for j, id := range x.ChannelIDs {
			sec.ChannelIds[j] = types.UUID(id)
		}
		out.Sections[i] = sec
	}
	return out
}

// HideConversation implements api.StrictServerInterface.
func (h *Handlers) HideConversation(ctx context.Context, r api.HideConversationRequestObject) (api.HideConversationResponseObject, error) {
	if err := h.parts.Sidebar.Hide(ctx, uuid.UUID(r.ChannelId)); err != nil {
		return nil, err
	}
	return api.HideConversation204Response{}, nil
}

// ShowConversation implements api.StrictServerInterface.
func (h *Handlers) ShowConversation(ctx context.Context, r api.ShowConversationRequestObject) (api.ShowConversationResponseObject, error) {
	if err := h.parts.Sidebar.Show(ctx, uuid.UUID(r.ChannelId)); err != nil {
		return nil, err
	}
	return api.ShowConversation204Response{}, nil
}
