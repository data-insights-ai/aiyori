// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package skills

import (
	"context"
	"maps"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// ForTemplates answers assistant.SkillParts with the service: a
// template's skill part is an assistant's skill, created and approved by
// the operations a person uses by hand (docs/explanation/templates.md).
type ForTemplates struct{ *Service }

var _ assistant.SkillParts = ForTemplates{}

// Inspect implements assistant.SkillParts.
func (f ForTemplates) Inspect(ctx context.Context, files map[string][]byte) (string, bool, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return "", false, err
	}
	manifest, parsed, err := Parse(fileList(files))
	if err != nil {
		return "", false, err
	}
	skill := Skill{Manifest: manifest, Digest: Digest(parsed)}
	return skill.Digest, canApprove(p, skill), nil
}

// MayCreate implements assistant.SkillParts.
func (f ForTemplates) MayCreate(ctx context.Context, assistantID uuid.UUID) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	return f.Manages(ctx, p, ScopeAssistant, assistantID)
}

// Create implements assistant.SkillParts.
func (f ForTemplates) Create(ctx context.Context, assistantID uuid.UUID, files map[string][]byte) (uuid.UUID, string, error) {
	v, err := f.Service.Create(ctx, NewSkill{Scope: ScopeAssistant, OwnerID: assistantID, Files: fileList(files)})
	return v.ID, v.Digest, err
}

// Contents implements assistant.SkillParts.
func (f ForTemplates) Contents(ctx context.Context, id uuid.UUID) (assistant.SkillContents, error) {
	skill, files, err := f.Service.Contents(ctx, id)
	out := make(map[string][]byte, len(files))
	for _, file := range files {
		out[file.Path] = file.Content
	}
	return assistant.SkillContents{Files: out, Digest: skill.Digest, Approved: skill.Approved()}, err
}

// Replace implements assistant.SkillParts.
func (f ForTemplates) Replace(ctx context.Context, id uuid.UUID, was string, files map[string][]byte) (string, error) {
	v, err := f.Service.replace(ctx, id, was, fileList(files))
	return v.Digest, err
}

// Approve implements assistant.SkillParts.
func (f ForTemplates) Approve(ctx context.Context, id uuid.UUID, digest string) error {
	_, err := f.Service.Approve(ctx, id, digest)
	return err
}

// Delete implements assistant.SkillParts.
func (f ForTemplates) Delete(ctx context.Context, id uuid.UUID) error {
	return f.Service.Delete(ctx, id)
}

// fileList is files in the order of their paths, as an upload lists them.
func fileList(files map[string][]byte) []File {
	out := make([]File, 0, len(files))
	for _, path := range slices.Sorted(maps.Keys(files)) {
		out = append(out, File{Path: path, Content: files[path]})
	}
	return out
}
