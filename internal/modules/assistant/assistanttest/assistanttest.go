// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package assistanttest has in-memory fakes of the assistant module's
// ports, for the tests of the service and of its HTTP adapter.
package assistanttest

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
)

// Store is an in-memory assistant.Store.
type Store struct {
	mu       sync.Mutex
	settings map[uuid.UUID]assistant.Settings
	// versions are every saved version by assistant, as the table keeps them.
	versions map[uuid.UUID]map[int]assistant.Settings
	// defaults is the default assistant by owner; uuid.Nil stands for
	// the organization, as NULL does in the table.
	defaults map[uuid.UUID]uuid.UUID
	// instructions are the organization's, for every assistant.
	instructions string
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{settings: map[uuid.UUID]assistant.Settings{}, versions: map[uuid.UUID]map[int]assistant.Settings{}, defaults: map[uuid.UUID]uuid.UUID{}}
}

func (s *Store) lock() func() { s.mu.Lock(); return s.mu.Unlock }

// InsertSettings implements assistant.Store.
func (s *Store) InsertSettings(_ context.Context, in assistant.Settings) error {
	defer s.lock()()
	s.settings[in.AssistantID] = in
	s.keep(in)
	return nil
}

// DeleteSettings implements assistant.Store.
func (s *Store) DeleteSettings(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	delete(s.settings, id)
	return nil
}

// Settings implements assistant.Store.
func (s *Store) Settings(_ context.Context, id uuid.UUID) (assistant.Settings, error) {
	defer s.lock()()
	in, ok := s.settings[id]
	if !ok {
		return assistant.Settings{}, assistant.ErrNotFound
	}
	in.Default = s.isDefault(id)
	return in, nil
}

// AllSettings implements assistant.Store.
func (s *Store) AllSettings(context.Context) (map[uuid.UUID]assistant.Settings, error) {
	defer s.lock()()
	out := maps.Clone(s.settings)
	for id, in := range out {
		in.Default = s.isDefault(id)
		out[id] = in
	}
	return out, nil
}

// UpdateSettings implements assistant.Store.
func (s *Store) UpdateSettings(_ context.Context, in assistant.Settings) error {
	defer s.lock()()
	if stored, ok := s.settings[in.AssistantID]; !ok || stored.Version != in.Version {
		return assistant.ErrConflict
	}
	in.Version++
	// The connector limit has its own setter (SetConnectorLimit).
	in.Connectors = s.settings[in.AssistantID].Connectors
	s.settings[in.AssistantID] = in
	s.keep(in)
	return nil
}

// OrganizationInstructions implements assistant.Store.
func (s *Store) OrganizationInstructions(context.Context) (string, error) {
	defer s.lock()()
	return s.instructions, nil
}

// SetOrganizationInstructions implements assistant.Store.
func (s *Store) SetOrganizationInstructions(_ context.Context, text string, _ uuid.UUID, _ time.Time) error {
	defer s.lock()()
	s.instructions = text
	return nil
}

// SetConnectorLimit implements assistant.Store.
func (s *Store) SetConnectorLimit(_ context.Context, id uuid.UUID, l assistant.ConnectorLimit) error {
	defer s.lock()()
	in, ok := s.settings[id]
	if !ok {
		return assistant.ErrNotFound
	}
	in.Connectors = l
	s.settings[id] = in
	return nil
}

// SetDefault implements assistant.Store.
func (s *Store) SetDefault(_ context.Context, id uuid.UUID, owner *uuid.UUID, isDefault bool) error {
	defer s.lock()()
	key := uuid.UUID{}
	if owner != nil {
		key = *owner
	}
	maps.DeleteFunc(s.defaults, func(_, a uuid.UUID) bool { return a == id })
	if isDefault {
		s.defaults[key] = id
	}
	return nil
}

func (s *Store) isDefault(id uuid.UUID) bool {
	for _, a := range s.defaults {
		if a == id {
			return true
		}
	}
	return false
}

// Len is how many assistants have settings.
func (s *Store) Len() int {
	defer s.lock()()
	return len(s.settings)
}

// Models is an assistant.Models with a fixed catalog.
type Models assistant.Catalog

// Catalog implements assistant.Models.
func (m Models) Catalog() assistant.Catalog { return assistant.Catalog(m) }

// TestModels is a catalog of two priced anthropic models, of which haiku
// is the cheaper (the one that decides in observe mode), an unpriced one
// and an openai one; and an anthropic embedding model.
var TestModels = Models{Models: []assistant.Model{
	{Provider: "anthropic", ID: "claude-sonnet-5-5", Label: "Claude Sonnet 5.5", Priced: true, PricePer1M: 18},
	{Provider: "anthropic", ID: "claude-haiku-5", Label: "Claude Haiku 5", Priced: true, PricePer1M: 6},
	{Provider: "anthropic", ID: "claude-preview", Label: "Claude Preview"},
	{Provider: "openai", ID: "gpt-6", Label: "GPT-6", Priced: true, PricePer1M: 20},
}, Embedders: []assistant.Model{
	{Provider: "anthropic", ID: "test-embed", Label: "Test embeddings", Priced: true, PricePer1M: 0.02, ContextWindow: 8192},
}}

// keep saves in's version.
func (s *Store) keep(in assistant.Settings) {
	if s.versions[in.AssistantID] == nil {
		s.versions[in.AssistantID] = map[int]assistant.Settings{}
	}
	s.versions[in.AssistantID][in.Version] = in
}

// Version returns a saved version; ErrNotFound for none.
func (s *Store) Version(_ context.Context, id uuid.UUID, v int) (feedback.Version, error) {
	defer s.lock()()
	saved, ok := s.versions[id][v]
	if !ok {
		return feedback.Version{}, assistant.ErrNotFound
	}
	return feedback.Version{Provider: saved.Provider, Model: saved.Model, Instructions: saved.Instructions}, nil
}

// Saved returns a saved version's settings as they were saved.
func (s *Store) Saved(id uuid.UUID, v int) assistant.Settings {
	defer s.lock()()
	return s.versions[id][v]
}

// DropOlderVersions keeps only an assistant's current version.
func (s *Store) DropOlderVersions(id uuid.UUID) {
	defer s.lock()()
	current := s.settings[id].Version
	for v := range s.versions[id] {
		if v != current {
			delete(s.versions[id], v)
		}
	}
}

// Versions lists the saved versions of an assistant, newest first.
func (s *Store) Versions(id uuid.UUID) []int {
	defer s.lock()()
	out := slices.Collect(maps.Keys(s.versions[id]))
	slices.Sort(out)
	slices.Reverse(out)
	return out
}
