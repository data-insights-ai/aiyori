// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// What the templates module applies a template's assistant and skill
// parts with (docs/explanation/templates.md): each check answers as the operation itself
// would, as the caller in ctx, without writing anything.

// CheckNew refuses what Create would refuse of in, without creating it:
// an owner the caller may not create for, a model outside the catalog,
// instructions past the limit and a name identity refuses.
func (s *Service) CheckNew(ctx context.Context, in NewAssistant) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if _, err := s.owner(ctx, p, in.Owner); err != nil {
		return err
	}
	if _, err := s.checked(Settings{Provider: in.Provider, Model: in.Model, Instructions: in.Instructions}); err != nil {
		return err
	}
	_, err = identity.NormalizeName("displayName", in.DisplayName)
	return err
}

// SkillParts are the skill operations a template's skill part runs, as
// the caller in ctx, on an assistant's skills. internal/skills implements
// them; the root cannot import it, as skills builds on the root, so the
// wire binds them (UseSkillParts).
type SkillParts interface {
	// Inspect is the digest files are stored under and whether the caller
	// could approve them by hand (approveSkill), refusing what is no
	// skill.
	Inspect(ctx context.Context, files map[string][]byte) (digest string, approves bool, err error)
	// MayCreate refuses a caller who may not manage the assistant's skills.
	MayCreate(ctx context.Context, assistantID uuid.UUID) error
	// Create stores the files as a skill of the assistant, waiting for
	// approval, and returns its id and digest.
	Create(ctx context.Context, assistantID uuid.UUID, files map[string][]byte) (uuid.UUID, string, error)
	// Contents are a skill's files as they are, for whoever manages it.
	Contents(ctx context.Context, id uuid.UUID) (SkillContents, error)
	// Replace puts files in the place of those of the digest was, which
	// then wait for approval, and returns their digest; ErrConflict once
	// the skill has others.
	Replace(ctx context.Context, id uuid.UUID, was string, files map[string][]byte) (string, error)
	Approve(ctx context.Context, id uuid.UUID, digest string) error
	Delete(ctx context.Context, id uuid.UUID) error
}

// SkillContents are a skill's files by path, the digest they are stored
// under and whether that is approved.
type SkillContents struct {
	Files    map[string][]byte
	Digest   string
	Approved bool
}

// UseSkillParts binds the skills' operations once the wire built them,
// after the service, on which they build.
func (s *Service) UseSkillParts(p SkillParts) { s.skillParts = p }

// SkillParts are the bound skills' operations; without any bound, every
// one is refused.
func (s *Service) SkillParts() SkillParts {
	if s.skillParts == nil {
		return noSkillParts{}
	}
	return s.skillParts
}

var errNoSkillParts = errors.New("assistant: no skills bound (UseSkillParts)")

type noSkillParts struct{}

func (noSkillParts) Inspect(context.Context, map[string][]byte) (string, bool, error) {
	return "", false, errNoSkillParts
}
func (noSkillParts) MayCreate(context.Context, uuid.UUID) error { return errNoSkillParts }
func (noSkillParts) Create(context.Context, uuid.UUID, map[string][]byte) (uuid.UUID, string, error) {
	return uuid.UUID{}, "", errNoSkillParts
}
func (noSkillParts) Contents(context.Context, uuid.UUID) (SkillContents, error) {
	return SkillContents{}, errNoSkillParts
}
func (noSkillParts) Replace(context.Context, uuid.UUID, string, map[string][]byte) (string, error) {
	return "", errNoSkillParts
}
func (noSkillParts) Approve(context.Context, uuid.UUID, string) error { return errNoSkillParts }
func (noSkillParts) Delete(context.Context, uuid.UUID) error          { return errNoSkillParts }
