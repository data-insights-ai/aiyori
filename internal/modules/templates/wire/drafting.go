// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/drafting"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// newDrafting is the drafting on what the modules and cores read.
func newDrafting(
	core module.Core, s *templates.Service, assistants drafting.Assistants, sets *datasets.Service, docs *documents.Service,
) (*drafting.Service, error) {
	flows, err := module.Need[drafting.Workflows](core, workflows.ModuleName)
	if err != nil {
		return nil, err
	}
	address := ""
	if core.PublicURL != nil {
		address = core.PublicURL.String()
	}
	return drafting.NewService(drafting.Ports{
		Catalog: s.Catalog(), Assistants: assistants, Workflows: flows, DataSets: sets, Documents: written{docs}, Chat: core.Chat,
		Channels: core.ChatParts.Channels, People: core.IdentityParts.People, Address: address,
	}), nil
}

// written reads documents as Markdown.
type written struct{ *documents.Service }

func (w written) Written(ctx context.Context, id uuid.UUID) (channelID uuid.UUID, title, markdown string, err error) {
	d, err := w.Get(ctx, id)
	if err != nil {
		return uuid.UUID{}, "", "", err
	}
	return d.ChannelID, d.Title, w.Markdown(d.Tree), nil
}
