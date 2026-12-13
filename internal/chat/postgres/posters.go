// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
)

// ChannelPosters implements chat.Store.
func (s *Store) ChannelPosters(ctx context.Context, channelID uuid.UUID) ([]chat.Poster, error) {
	rows, err := s.q(ctx).ChannelPosters(ctx, channelID)
	if err != nil {
		return nil, err
	}
	out := make([]chat.Poster, len(rows))
	for i, r := range rows {
		out[i] = chat.Poster{Kind: chat.PosterKind(r.Kind), ID: r.PosterID}
	}
	return out, nil
}

// SetChannelPosters implements channels.Store: those already named keep
// when they were added. Those named now are a microsecond apart in the
// order given, since the list is read in the order of these times.
func (s *Store) SetChannelPosters(ctx context.Context, channelID uuid.UUID, posters []chat.Poster, at time.Time) error {
	keep := make([]uuid.UUID, len(posters))
	for i, p := range posters {
		keep[i] = p.ID
	}
	if err := s.q(ctx).KeepChannelPosters(ctx, gen.KeepChannelPostersParams{ChannelID: channelID, Keep: keep}); err != nil {
		return err
	}
	for i, p := range posters {
		named := at.Add(time.Duration(i) * time.Microsecond)
		if err := s.q(ctx).AddChannelPoster(ctx, gen.AddChannelPosterParams{ChannelID: channelID, PosterID: p.ID, Kind: string(p.Kind), AddedAt: named}); err != nil {
			return err
		}
	}
	return nil
}

// ForgetPoster implements channels.Store.
func (s *Store) ForgetPoster(ctx context.Context, p chat.Poster) ([]uuid.UUID, error) {
	return s.q(ctx).ForgetPoster(ctx, gen.ForgetPosterParams{PosterID: p.ID, Kind: string(p.Kind)})
}
