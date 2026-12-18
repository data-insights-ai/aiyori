// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/labels"
)

// labelData is the labels and which channels have them.
type labelData struct {
	set map[uuid.UUID]labels.Label
	on  map[[2]uuid.UUID]time.Time // by channel and label
}

func newLabelData() labelData {
	return labelData{set: map[uuid.UUID]labels.Label{}, on: map[[2]uuid.UUID]time.Time{}}
}

func (d labelData) clone() labelData {
	return labelData{set: maps.Clone(d.set), on: maps.Clone(d.on)}
}

// has reports whether the channel has the label, for the directory.
func (d labelData) has(channelID, labelID uuid.UUID) bool {
	_, ok := d.on[[2]uuid.UUID{channelID, labelID}]
	return ok
}

// taken refuses a name another label than id has, ignoring case, as the
// unique index does.
func (d labelData) taken(id uuid.UUID, name string) error {
	for _, l := range d.set {
		if l.ID != id && strings.EqualFold(l.Name, name) {
			return fmt.Errorf("%w: name: taken by another label", chat.ErrConflict)
		}
	}
	return nil
}

// InsertLabel implements labels.Store.
func (s *Store) InsertLabel(_ context.Context, l labels.Label) error {
	defer s.lock()()
	if err := s.data.labels.taken(l.ID, l.Name); err != nil {
		return err
	}
	s.data.labels.set[l.ID] = l
	return nil
}

// RenameLabel implements labels.Store.
func (s *Store) RenameLabel(_ context.Context, id uuid.UUID, name string) error {
	defer s.lock()()
	l, ok := s.data.labels.set[id]
	if !ok {
		return chat.ErrNotFound
	}
	if err := s.data.labels.taken(id, name); err != nil {
		return err
	}
	l.Name = name
	s.data.labels.set[id] = l
	return nil
}

// Label implements labels.Store.
func (s *Store) Label(_ context.Context, id uuid.UUID) (labels.Label, error) {
	defer s.lock()()
	l, ok := s.data.labels.set[id]
	if !ok {
		return labels.Label{}, chat.ErrNotFound
	}
	return l, nil
}

// LabelForKeyShare implements labels.Store; the fake's transactions run
// one at a time.
func (s *Store) LabelForKeyShare(ctx context.Context, id uuid.UUID) (labels.Label, error) {
	return s.Label(ctx, id)
}

// LabelForUpdate implements labels.Store.
func (s *Store) LabelForUpdate(ctx context.Context, id uuid.UUID) (labels.Label, error) {
	return s.Label(ctx, id)
}

// LockLabels implements labels.Store; the fake's transactions run one at
// a time.
func (*Store) LockLabels(context.Context) error { return nil }

// Labels implements labels.Store.
func (s *Store) Labels(_ context.Context) ([]labels.Label, error) {
	defer s.lock()()
	return byName(slices.Collect(maps.Values(s.data.labels.set))), nil
}

// CountLabels implements labels.Store.
func (s *Store) CountLabels(_ context.Context) (int, error) {
	defer s.lock()()
	return len(s.data.labels.set), nil
}

// DeleteLabel implements labels.Store.
func (s *Store) DeleteLabel(_ context.Context, id uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	if _, ok := s.data.labels.set[id]; !ok {
		return nil, chat.ErrNotFound
	}
	var channels []uuid.UUID
	for k := range s.data.labels.on {
		if k[1] == id {
			channels = append(channels, k[0])
			delete(s.data.labels.on, k)
		}
	}
	delete(s.data.labels.set, id)
	slices.SortFunc(channels, uuid.UUID.Compare)
	return channels, nil
}

// AddChannelLabel implements labels.Store; a label or channel that is
// not there is chat.ErrNotFound, as the foreign keys refuse it.
func (s *Store) AddChannelLabel(_ context.Context, channelID, labelID uuid.UUID, at time.Time) (bool, error) {
	defer s.lock()()
	_, label := s.data.labels.set[labelID]
	_, channel := s.data.channels[channelID]
	if !label || !channel {
		return false, chat.ErrNotFound
	}
	if s.data.labels.has(channelID, labelID) {
		return false, nil
	}
	s.data.labels.on[[2]uuid.UUID{channelID, labelID}] = at
	return true, nil
}

// RemoveChannelLabel implements labels.Store.
func (s *Store) RemoveChannelLabel(_ context.Context, channelID, labelID uuid.UUID) (bool, error) {
	defer s.lock()()
	if !s.data.labels.has(channelID, labelID) {
		return false, nil
	}
	delete(s.data.labels.on, [2]uuid.UUID{channelID, labelID})
	return true, nil
}

// LabelsOfChannel implements labels.Store.
func (s *Store) LabelsOfChannel(_ context.Context, channelID uuid.UUID) ([]labels.Label, error) {
	defer s.lock()()
	var out []labels.Label
	for k := range s.data.labels.on {
		if k[0] == channelID {
			out = append(out, s.data.labels.set[k[1]])
		}
	}
	return byName(out), nil
}

// LabelPlaces implements labels.Store.
func (s *Store) LabelPlaces(_ context.Context, labelID uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for k := range s.data.labels.on {
		if c, ok := s.data.channels[k[0]]; ok && k[1] == labelID && labels.Place(c) {
			out = append(out, k[0])
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out, nil
}

// byName sorts labels by name ignoring case, then id, as the store does.
func byName(ls []labels.Label) []labels.Label {
	slices.SortFunc(ls, func(a, b labels.Label) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), a.ID.Compare(b.ID))
	})
	return ls
}
