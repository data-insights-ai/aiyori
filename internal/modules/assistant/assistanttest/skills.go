// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
)

// Skills is an in-memory skills.Store; it keeps the events of the
// writes that succeeded.
type Skills struct {
	mu     sync.Mutex
	skills map[uuid.UUID]skills.Skill
	files  map[uuid.UUID][]skills.File
	events []assistant.Event
}

// Events are the events of the writes so far, oldest first.
func (s *Skills) Events() []assistant.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.events)
}

// NewSkills returns an empty store.
func NewSkills() *Skills {
	return &Skills{skills: map[uuid.UUID]skills.Skill{}, files: map[uuid.UUID][]skills.File{}}
}

// SetFiles puts files in place of a skill's without anything else, as a
// change behind the service's back would.
func (s *Skills) SetFiles(id uuid.UUID, files []skills.File) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files[id] = slices.Clone(files)
}

func (s *Skills) taken(skill skills.Skill) bool {
	for _, other := range s.skills {
		if other.ID != skill.ID && other.Scope == skill.Scope && other.OwnerID == skill.OwnerID && other.Name == skill.Name {
			return true
		}
	}
	return false
}

// InsertSkill implements skills.Store.
func (s *Skills) InsertSkill(_ context.Context, skill skills.Skill, files []skills.File, ev assistant.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.taken(skill) {
		return fmt.Errorf("%w: name", assistant.ErrConflict)
	}
	s.skills[skill.ID], s.files[skill.ID] = skill, slices.Clone(files)
	s.events = append(s.events, ev)
	return nil
}

// ReplaceSkill implements skills.Store.
func (s *Skills) ReplaceSkill(_ context.Context, skill skills.Skill, was string, files []skills.File, ev assistant.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.skills[skill.ID]
	if !ok {
		return assistant.ErrNotFound
	}
	if old.Digest != was {
		return fmt.Errorf("%w: digest", assistant.ErrConflict)
	}
	if s.taken(skill) {
		return fmt.Errorf("%w: name", assistant.ErrConflict)
	}
	skill.ApprovedDigest, skill.ApprovedBy, skill.ApprovedAt = old.ApprovedDigest, old.ApprovedBy, old.ApprovedAt
	s.skills[skill.ID], s.files[skill.ID] = skill, slices.Clone(files)
	s.events = append(s.events, ev)
	return nil
}

// ApproveSkill implements skills.Store.
func (s *Skills) ApproveSkill(_ context.Context, id uuid.UUID, digest string, by uuid.UUID, at time.Time, ev assistant.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	skill, ok := s.skills[id]
	if !ok || skill.Digest != digest {
		return fmt.Errorf("%w: digest", assistant.ErrConflict)
	}
	skill.ApprovedDigest, skill.ApprovedBy, skill.ApprovedAt = digest, by, &at
	s.skills[id] = skill
	s.events = append(s.events, ev)
	return nil
}

// DeleteSkill implements skills.Store.
func (s *Skills) DeleteSkill(_ context.Context, id uuid.UUID, ev assistant.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.skills[id]; !ok {
		return assistant.ErrNotFound
	}
	delete(s.skills, id)
	delete(s.files, id)
	s.events = append(s.events, ev)
	return nil
}

// DeleteSkillsOfSource implements skills.Store.
func (s *Skills) DeleteSkillsOfSource(_ context.Context, connectorID uuid.UUID, eventOf func(skills.Skill) assistant.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, skill := range s.skills {
		if skill.Source != nil && skill.Source.ConnectorID == connectorID {
			delete(s.skills, id)
			delete(s.files, id)
			s.events = append(s.events, eventOf(skill))
		}
	}
	return nil
}

// Skill implements skills.Store.
func (s *Skills) Skill(_ context.Context, id uuid.UUID) (skills.Skill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	skill, ok := s.skills[id]
	if !ok {
		return skills.Skill{}, assistant.ErrNotFound
	}
	return skill, nil
}

// Skills implements skills.Store.
func (s *Skills) Skills(_ context.Context, scope skills.Scope, owners []uuid.UUID) ([]skills.Skill, error) {
	return s.where(func(skill skills.Skill) bool {
		return skill.Scope == scope && (owners == nil || slices.Contains(owners, skill.OwnerID))
	}), nil
}

// ApprovedSkills implements skills.Store.
func (s *Skills) ApprovedSkills(_ context.Context, sc runs.SkillScopes) ([]skills.Skill, error) {
	of := map[skills.Scope]uuid.UUID{skills.ScopeChannel: sc.ChannelID, skills.ScopePerson: sc.PersonID, skills.ScopeAssistant: sc.AssistantID}
	return s.where(func(skill skills.Skill) bool {
		owner, scoped := of[skill.Scope]
		return skill.Approved() && (!scoped || owner != uuid.Nil() && owner == skill.OwnerID)
	}), nil
}

func (s *Skills) where(keep func(skills.Skill) bool) []skills.Skill {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []skills.Skill
	for _, skill := range s.skills {
		if keep(skill) {
			out = append(out, skill)
		}
	}
	slices.SortFunc(out, func(a, b skills.Skill) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// Files implements skills.Store.: by path, as the table orders them.
func (s *Skills) Files(_ context.Context, id uuid.UUID) ([]skills.File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return byPath(s.files[id]), nil
}

// byPath are files in path order, as the tables order them.
func byPath(files []skills.File) []skills.File {
	out := slices.Clone(files)
	slices.SortFunc(out, func(a, b skills.File) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// SkillOfSource implements skills.Store.
func (s *Skills) SkillOfSource(_ context.Context, connectorID uuid.UUID, uri string) (skills.Skill, error) {
	found := s.where(func(skill skills.Skill) bool {
		return skill.Source != nil && skill.Source.ConnectorID == connectorID && skill.Source.URI == uri
	})
	if len(found) == 0 {
		return skills.Skill{}, assistant.ErrNotFound
	}
	return found[0], nil
}
