// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectorstest

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// Sealer is a connectors.Sealer that reverses the bytes and prefixes Key
// and the binding, so a test sees a sealed token is not the token and
// opens only with its key and binding.
type Sealer struct{ Key string }

// Seal implements connectors.Sealer.
func (s Sealer) Seal(_ context.Context, plain []byte, binding ...string) ([]byte, error) {
	out := []byte(s.Key + strings.Join(binding, "|") + "#")
	reversed := slices.Clone(plain)
	slices.Reverse(reversed)
	return append(out, reversed...), nil
}

// Open implements connectors.Sealer.
func (s Sealer) Open(_ context.Context, sealed []byte, binding ...string) ([]byte, error) {
	prefix := s.Key + strings.Join(binding, "|") + "#"
	rest, ok := strings.CutPrefix(string(sealed), prefix)
	if !ok {
		return nil, errors.New("connectorstest: sealed for another binding")
	}
	plain := []byte(rest)
	slices.Reverse(plain)
	return plain, nil
}

// Scopes are connectors.Scopes as an admin-run workspace answers them:
// an admin manages every scope, a person their own and the channels and
// assistants Owners names them for; each scope's audience is its owner's
// topic. Owners maps a channel or an assistant to its owner.
type Scopes struct {
	Owners map[uuid.UUID]uuid.UUID
}

// Manages implements connectors.Scopes.
func (s Scopes) Manages(_ context.Context, p identity.Principal, scope connectors.Scope, owner uuid.UUID) error {
	switch {
	case p.ActsAsAdmin():
		return nil
	case scope == connectors.ScopePerson && owner == p.UserID:
		return nil
	case scope != connectors.ScopeOrganization && s.Owners[owner] == p.UserID:
		return nil
	}
	return connectors.ErrForbidden
}

// Audience implements connectors.Scopes.
func (s Scopes) Audience(_ context.Context, scope connectors.Scope, owner uuid.UUID) ([]string, error) {
	switch {
	case scope == connectors.ScopePerson:
		return []string{chat.UserTopic(owner)}, nil
	case s.Owners[owner] != uuid.Nil():
		return []string{chat.UserTopic(s.Owners[owner])}, nil
	}
	return nil, nil
}

// OwnerOf implements connectors.Scopes: the assistant's owner in Owners,
// nil for the organization's.
func (s Scopes) OwnerOf(_ context.Context, assistantID uuid.UUID) (*uuid.UUID, error) {
	if owner, ok := s.Owners[assistantID]; ok {
		return &owner, nil
	}
	return nil, nil
}

// Skills are connectors.Skills in memory: the skills imported by their
// URI, and a frontmatter of YAML's "key: value" lines between "---".
type Skills struct {
	mu       sync.Mutex
	imported map[string]connectors.ImportedSkill
	// Taken are the names Import refuses as taken.
	Taken []string
}

// Bounds implements connectors.Skills: 200 files and 2 MiB, as skills'.
func (*Skills) Bounds() (int, int64) { return 200, 2 << 20 }

// Frontmatter implements connectors.Skills.
func (*Skills) Frontmatter(content []byte) (map[string]any, error) {
	body, ok := strings.CutPrefix(string(content), "---\n")
	front, _, closed := strings.Cut(body, "\n---")
	if !ok || !closed {
		return nil, connectors.ErrInvalidInput
	}
	out := map[string]any{}
	for line := range strings.Lines(front) {
		key, value, found := strings.Cut(strings.TrimSpace(line), ":")
		if !found {
			return nil, connectors.ErrInvalidInput
		}
		out[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return out, nil
}

// Import implements connectors.Skills.
func (s *Skills) Import(_ context.Context, in connectors.ImportedSkill) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, name := range s.Taken {
		if strings.HasSuffix(in.URI, "/"+name+"/SKILL.md") {
			return connectors.ErrConflict
		}
	}
	if s.imported == nil {
		s.imported = map[string]connectors.ImportedSkill{}
	}
	s.imported[in.URI] = in
	return nil
}

// Imported are the skills imported, by their URI.
func (s *Skills) Imported() map[string]connectors.ImportedSkill {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.imported)
}
