// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/labels"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
)

func toLabel(l gen.ChatLabel) labels.Label {
	return labels.Label{ID: l.ID, Name: l.Name, CreatedAt: l.CreatedAt}
}

func toLabels(rows []gen.ChatLabel, err error) ([]labels.Label, error) {
	out := make([]labels.Label, len(rows))
	for i, l := range rows {
		out[i] = toLabel(l)
	}
	return out, schema.Err(err)
}

// InsertLabel implements labels.Store.
func (s *Store) InsertLabel(ctx context.Context, l labels.Label) error {
	return schema.Err(s.q(ctx).InsertLabel(ctx, gen.InsertLabelParams{ID: l.ID, Name: l.Name, CreatedAt: l.CreatedAt}))
}

// RenameLabel implements labels.Store.
func (s *Store) RenameLabel(ctx context.Context, id uuid.UUID, name string) error {
	return schema.One(s.q(ctx).RenameLabel(ctx, gen.RenameLabelParams{ID: id, Name: name}))
}

// Label implements labels.Store.
func (s *Store) Label(ctx context.Context, id uuid.UUID) (labels.Label, error) {
	l, err := s.q(ctx).Label(ctx, id)
	return toLabel(l), schema.Err(err)
}

// LabelForKeyShare implements labels.Store.
func (s *Store) LabelForKeyShare(ctx context.Context, id uuid.UUID) (labels.Label, error) {
	l, err := s.q(ctx).LabelForKeyShare(ctx, id)
	return toLabel(l), schema.Err(err)
}

// LabelForUpdate implements labels.Store.
func (s *Store) LabelForUpdate(ctx context.Context, id uuid.UUID) (labels.Label, error) {
	l, err := s.q(ctx).LabelForUpdate(ctx, id)
	return toLabel(l), schema.Err(err)
}

// Labels implements labels.Store.
func (s *Store) Labels(ctx context.Context) ([]labels.Label, error) {
	return toLabels(s.q(ctx).Labels(ctx))
}

// LockLabels implements labels.Store.
func (s *Store) LockLabels(ctx context.Context) error {
	return s.q(ctx).LockLabels(ctx)
}

// CountLabels implements labels.Store.
func (s *Store) CountLabels(ctx context.Context) (int, error) {
	n, err := s.q(ctx).CountLabels(ctx)
	return int(n), err
}

// DeleteLabel implements labels.Store.
func (s *Store) DeleteLabel(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error) {
	channels, err := s.q(ctx).TakeLabelOff(ctx, id)
	if err != nil {
		return nil, err
	}
	return channels, schema.One(s.q(ctx).DeleteLabel(ctx, id))
}

// AddChannelLabel implements labels.Store.
func (s *Store) AddChannelLabel(ctx context.Context, channelID, labelID uuid.UUID, at time.Time) (bool, error) {
	rows, err := s.q(ctx).AddChannelLabel(ctx, gen.AddChannelLabelParams{ChannelID: channelID, LabelID: labelID, AddedAt: at})
	return rows == 1, err
}

// RemoveChannelLabel implements labels.Store.
func (s *Store) RemoveChannelLabel(ctx context.Context, channelID, labelID uuid.UUID) (bool, error) {
	rows, err := s.q(ctx).RemoveChannelLabel(ctx, gen.RemoveChannelLabelParams{ChannelID: channelID, LabelID: labelID})
	return rows == 1, err
}

// LabelsOfChannel implements labels.Store.
func (s *Store) LabelsOfChannel(ctx context.Context, channelID uuid.UUID) ([]labels.Label, error) {
	return toLabels(s.q(ctx).LabelsOfChannel(ctx, channelID))
}

// LabelPlaces implements labels.Store.
func (s *Store) LabelPlaces(ctx context.Context, labelID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := s.q(ctx).LabelPlaces(ctx, labelID)
	return ids, schema.Err(err)
}
