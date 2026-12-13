// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package skills

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// maxRunSkills bounds the skills a run lists: each costs its description
// in every call's context.
const maxRunSkills = 20

// maxRead bounds what one read of a skill gives the model, in bytes.
const maxRead = 40000

// rank orders the scopes for a name that more of them use: the one the
// run is in (its channel, or its person) first, then the assistant's,
// then the organization's.
var rank = map[Scope]int{ScopeChannel: 0, ScopePerson: 0, ScopeAssistant: 1, ScopeOrganization: 2}

// Applicable implements assistant.Skills: the approved skills of the
// run's scopes, one per name, by name. An imported skill whose name
// another skill of the run has is left out: a server's skill never shadows
// one of another origin, nor is it shadowed unseen (MCP Skills extension).
func (s *Service) Applicable(ctx context.Context, scopes runs.SkillScopes) ([]runs.SkillCard, error) {
	all, err := s.store.ApprovedSkills(ctx, scopes)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(all, func(a, b Skill) int { return rank[a.Scope] - rank[b.Scope] })
	named := map[string]int{}
	for _, skill := range all {
		named[skill.Name]++
	}
	var out []runs.SkillCard
	seen := map[string]bool{}
	for _, skill := range all {
		clash := skill.Source != nil && named[skill.Name] > 1
		if !skill.Approved() || clash || seen[skill.Name] || len(out) == maxRunSkills {
			continue
		}
		seen[skill.Name] = true
		out = append(out, runs.SkillCard{
			ID: skill.ID, Name: skill.Name, Description: skill.Description, Digest: skill.Digest,
			Scripts: skill.Scripts, Network: string(skill.Network), Resources: skill.Resources, ReadsAPI: skill.API == APIRead,
		})
	}
	slices.SortFunc(out, func(a, b runs.SkillCard) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// ReadSkill implements assistant.Skills. The files are read again and
// their digest checked against the card's, which was approved, so a run
// reads only what someone approved.
func (s *Service) ReadSkill(ctx context.Context, card runs.SkillCard, path string) (string, error) {
	files, err := s.approvedFiles(ctx, card)
	if err != nil {
		return "", err
	}
	if path == "" || path == skillFile {
		return cut(Body(files)), nil
	}
	i := slices.IndexFunc(files, func(f File) bool { return f.Path == path })
	if i < 0 {
		return "", assistant.ErrNotFound
	}
	if !utf8.Valid(files[i].Content) {
		return fmt.Sprintf("%s is a binary file of %d bytes; it cannot be read as text.", path, len(files[i].Content)), nil
	}
	return cut(string(files[i].Content)), nil
}

// cut bounds a read to maxRead bytes, at a character, and says so.
func cut(text string) string {
	if len(text) <= maxRead {
		return text
	}
	end := maxRead
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + "\n[cut: the file is longer]"
}

// SkillFiles implements assistant.Skills: the files a run puts into its
// sandbox, checked against the approved digest as for ReadSkill.
func (s *Service) SkillFiles(ctx context.Context, card runs.SkillCard) ([]runs.SandboxFile, error) {
	files, err := s.approvedFiles(ctx, card)
	if err != nil {
		return nil, err
	}
	out := make([]runs.SandboxFile, len(files))
	for i, f := range files {
		out[i] = runs.SandboxFile{Path: f.Path, Content: f.Content, Script: isScript(f)}
	}
	return out, nil
}

// approvedFiles are the card's skill's files while the skill is approved
// and they are the ones its digest pins; ErrNotFound otherwise.
func (s *Service) approvedFiles(ctx context.Context, card runs.SkillCard) ([]File, error) {
	skill, err := s.store.Skill(ctx, card.ID)
	if err != nil {
		return nil, err
	}
	if !skill.Approved() || skill.Digest != card.Digest {
		return nil, assistant.ErrNotFound
	}
	files, err := s.store.Files(ctx, card.ID)
	if err != nil {
		return nil, err
	}
	if Digest(files) != card.Digest {
		return nil, assistant.ErrNotFound
	}
	return files, nil
}

// InScopes are every skill of the run's scopes, approved or not, by scope
// and name, for the view of what an assistant can do; it checks no caller,
// its caller decided which scopes the asker may see.
func (s *Service) InScopes(ctx context.Context, scopes runs.SkillScopes) ([]Skill, error) {
	owners := map[Scope]uuid.UUID{ScopeOrganization: {}, ScopeAssistant: scopes.AssistantID, ScopeChannel: scopes.ChannelID, ScopePerson: scopes.PersonID}
	var out []Skill
	for _, scope := range []Scope{ScopeOrganization, ScopeAssistant, ScopeChannel, ScopePerson} {
		owner := owners[scope]
		if scope != ScopeOrganization && owner == (uuid.UUID{}) {
			continue
		}
		var of []uuid.UUID
		if scope != ScopeOrganization {
			of = []uuid.UUID{owner}
		}
		list, err := s.store.Skills(ctx, scope, of)
		if err != nil {
			return nil, err
		}
		slices.SortFunc(list, func(a, b Skill) int { return strings.Compare(a.Name, b.Name) })
		out = append(out, list...)
	}
	return out, nil
}
