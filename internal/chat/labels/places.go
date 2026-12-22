// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package labels

// A label as a workspace workflow's place (docs/explanation/workflows.md, "A label as a
// place"): the workflows module's engine finds the channels a label is
// on, and a channel's labels, when an event or a schedule asks, with no
// caller. Neither is an API operation: the engine starts runs there and
// tells their own topics of a change, which only their readers hear; it
// lists them to no caller. A direct, archived or end-to-end encrypted
// channel is never a place, labeled or not.

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Places are the channels with the label that may be a place, by id,
// checking no caller.
func (s *Service) Places(ctx context.Context, labelID uuid.UUID) ([]uuid.UUID, error) {
	return s.store.LabelPlaces(ctx, labelID)
}

// PlaceLabels are the ids of a channel's labels while it may be a place,
// checking no caller; none for a direct, archived or encrypted channel,
// or one that is gone.
func (s *Service) PlaceLabels(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	c, err := s.store.ChannelByID(ctx, channelID)
	if errors.Is(err, chat.ErrNotFound) {
		return nil, nil
	}
	if err != nil || !Place(c) {
		return nil, err
	}
	ls, err := s.store.LabelsOfChannel(ctx, channelID)
	ids := make([]uuid.UUID, len(ls))
	for i, l := range ls {
		ids[i] = l.ID
	}
	return ids, err
}

// Place reports whether c may be a workspace workflow's place: no direct,
// archived or end-to-end encrypted conversation.
func Place(c chat.Channel) bool {
	return c.Kind != chat.KindDirect && !c.Encrypted && !c.Archived()
}
