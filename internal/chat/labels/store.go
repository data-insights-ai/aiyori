// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package labels

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Label is a name admins define and a channel's owners put on their
// channel ("customer", "project").
type Label struct {
	ID        uuid.UUID
	Name      string
	CreatedAt time.Time
}

// Store is what the labels keep in chat's database; chat's postgres store
// implements it.
type Store interface {
	chat.Store
	// InsertLabel stores a new label; chat.ErrConflict when another has
	// its name, ignoring case.
	InsertLabel(ctx context.Context, l Label) error
	// RenameLabel changes a label's name; chat.ErrNotFound when there is
	// none, chat.ErrConflict when another has the name.
	RenameLabel(ctx context.Context, id uuid.UUID, name string) error
	// Label is one label; chat.ErrNotFound when there is none.
	Label(ctx context.Context, id uuid.UUID) (Label, error)
	// LabelForKeyShare is Label, held against LabelForUpdate until the end
	// of the transaction, so a label put on a channel is not deleted
	// unseen meanwhile.
	LabelForKeyShare(ctx context.Context, id uuid.UUID) (Label, error)
	// LabelForUpdate is Label, locked until the end of the transaction.
	LabelForUpdate(ctx context.Context, id uuid.UUID) (Label, error)
	// LockLabels holds the set of labels until the end of the transaction
	// against another LockLabels, so a count stays true to its insert.
	LockLabels(ctx context.Context) error
	// Labels are every label, by name ignoring case; CountLabels how many.
	Labels(ctx context.Context) ([]Label, error)
	CountLabels(ctx context.Context) (int, error)
	// DeleteLabel takes the label off every channel and deletes it; it
	// returns those channels, by id. chat.ErrNotFound when there is none.
	DeleteLabel(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error)
	// AddChannelLabel puts the label on the channel and reports whether it
	// was not on it; RemoveChannelLabel takes it off and reports whether
	// it was.
	AddChannelLabel(ctx context.Context, channelID, labelID uuid.UUID, at time.Time) (bool, error)
	RemoveChannelLabel(ctx context.Context, channelID, labelID uuid.UUID) (bool, error)
	// LabelsOfChannel are the channel's labels, by name ignoring case.
	LabelsOfChannel(ctx context.Context, channelID uuid.UUID) ([]Label, error)
	// LabelPlaces are the channels with the label that are neither direct,
	// end-to-end encrypted nor archived, by id.
	LabelPlaces(ctx context.Context, labelID uuid.UUID) ([]uuid.UUID, error)
}
