// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
	"github.com/data-insights-ai/aiyori/internal/chat/sidebar"
)

// section is one section in the sections column.
type section struct {
	ID         uuid.UUID   `json:"id,omitzero"`
	Kind       string      `json:"kind"`
	Name       string      `json:"name,omitzero"`
	Collapsed  bool        `json:"collapsed,omitzero"`
	Sort       string      `json:"sort"`
	ChannelIDs []uuid.UUID `json:"channelIds"`
}

// Sidebar implements chat.Store.
func (s *Store) Sidebar(ctx context.Context, userID uuid.UUID) (sidebar.Sidebar, error) {
	r, err := s.q(ctx).Sidebar(ctx, userID)
	if err != nil {
		return sidebar.Sidebar{}, schema.Err(err)
	}
	var rows []section
	if err := json.Unmarshal(r.Sections, &rows); err != nil {
		return sidebar.Sidebar{}, fmt.Errorf("decode sidebar: %w", err)
	}
	sb := sidebar.Sidebar{UserID: r.UserID, UpdatedAt: r.UpdatedAt, Sections: make([]sidebar.Section, len(rows))}
	for i, x := range rows {
		sb.Sections[i] = sidebar.Section{
			ID: x.ID, Kind: sidebar.SectionKind(x.Kind), Name: x.Name, Collapsed: x.Collapsed,
			Sort: sidebar.SectionSort(x.Sort), ChannelIDs: append([]uuid.UUID{}, x.ChannelIDs...),
		}
	}
	return sb, nil
}

// SetSidebar implements chat.Store.
func (s *Store) SetSidebar(ctx context.Context, sb sidebar.Sidebar, was *time.Time) (bool, error) {
	rows := make([]section, len(sb.Sections))
	for i, x := range sb.Sections {
		rows[i] = section{
			ID: x.ID, Kind: string(x.Kind), Name: x.Name, Collapsed: x.Collapsed,
			Sort: string(x.Sort), ChannelIDs: append([]uuid.UUID{}, x.ChannelIDs...),
		}
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return false, fmt.Errorf("encode sidebar: %w", err)
	}
	var stored int64
	if was == nil {
		stored, err = s.q(ctx).InsertSidebar(ctx, gen.InsertSidebarParams{UserID: sb.UserID, Sections: raw, UpdatedAt: sb.UpdatedAt})
	} else {
		stored, err = s.q(ctx).UpdateSidebar(ctx, gen.UpdateSidebarParams{UserID: sb.UserID, Sections: raw, UpdatedAt: sb.UpdatedAt, Was: *was})
	}
	return stored > 0, schema.Err(err)
}

// MemberChannelsAmong implements chat.Store.
func (s *Store) MemberChannelsAmong(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).MemberChannelsAmong(ctx, gen.MemberChannelsAmongParams{UserID: userID, Ids: ids})
}
