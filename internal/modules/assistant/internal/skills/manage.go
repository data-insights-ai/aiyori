// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package skills

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// Filter picks the skills to list: of a scope, and of one owner, or of
// every owner of the scope for an admin. A person's without an owner are
// the caller's own.
type Filter struct {
	Scope   Scope
	OwnerID *uuid.UUID
}

// Summary is a skill in a list, with what the caller may do with it.
type Summary struct {
	Skill
	Rights
}

// List lists the skills of a scope the caller manages.
func (s *Service) List(ctx context.Context, f Filter) ([]Summary, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	var owners []uuid.UUID
	switch {
	case f.Scope == ScopeOrganization:
		err = forbiddenUnless(p.ActsAsAdmin())
	case f.OwnerID != nil:
		err = s.Manages(ctx, p, f.Scope, *f.OwnerID)
		owners = []uuid.UUID{*f.OwnerID}
	case f.Scope == ScopePerson && !p.ActsAsAdmin():
		owners = []uuid.UUID{p.UserID}
	case f.Scope == ScopeChannel, f.Scope == ScopePerson, f.Scope == ScopeAssistant:
		err = forbiddenUnless(p.ActsAsAdmin())
	default:
		err = invalidScope()
	}
	if err != nil {
		return nil, err
	}
	all, err := s.store.Skills(ctx, f.Scope, owners)
	if err != nil {
		return nil, err
	}
	out := make([]Summary, len(all))
	for i, skill := range all {
		out[i] = Summary{Skill: skill, Rights: rights(p, skill)}
	}
	return out, nil
}

// NewSkill is a skill to store: whose, and its files, each at its path.
type NewSkill struct {
	Scope Scope
	// OwnerID is the channel or assistant; the caller for a person's,
	// none for the organization's.
	OwnerID uuid.UUID
	Files   []File
}

// Create stores a skill the caller may manage, refused with the reason
// when it does not follow the format (*Invalid). It waits for approval.
func (s *Service) Create(ctx context.Context, in NewSkill) (View, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return View{}, err
	}
	switch in.Scope {
	case ScopeOrganization:
		in.OwnerID = uuid.Nil()
	case ScopePerson:
		in.OwnerID = p.UserID
	}
	if err := s.refuseChannelInDemo(in.Scope); err != nil {
		return View{}, err
	}
	if err := s.Manages(ctx, p, in.Scope, in.OwnerID); err != nil {
		return View{}, err
	}
	manifest, files, err := Parse(in.Files)
	if err != nil {
		return View{}, err
	}
	now := s.now()
	skill := Skill{
		ID: uuid.NewV7(), Scope: in.Scope, OwnerID: in.OwnerID, Manifest: manifest, Digest: Digest(files), Size: sizeOf(files),
		CreatedBy: p.UserID, CreatedAt: now, UpdatedBy: p.UserID, UpdatedAt: now,
	}
	ev, err := s.event(ctx, skill)
	if err != nil {
		return View{}, err
	}
	if err := s.store.InsertSkill(ctx, skill, files, ev); err != nil {
		return View{}, err
	}
	s.record(ctx, audit.SkillCreated, skill)
	return view(p, skill, files), nil
}

// Skill is one skill the caller manages, with its files and body.
func (s *Service) Skill(ctx context.Context, id uuid.UUID) (View, error) {
	p, skill, err := s.managed(ctx, id, manage)
	if err != nil {
		return View{}, err
	}
	files, err := s.store.Files(ctx, id)
	if err != nil {
		return View{}, err
	}
	return view(p, skill, files), nil
}

// File is one file of a skill the caller manages.
func (s *Service) File(ctx context.Context, id uuid.UUID, path string) (File, error) {
	if _, _, err := s.managed(ctx, id, manage); err != nil {
		return File{}, err
	}
	files, err := s.store.Files(ctx, id)
	if err != nil {
		return File{}, err
	}
	i := slices.IndexFunc(files, func(f File) bool { return f.Path == path })
	if i < 0 {
		return File{}, assistant.ErrNotFound
	}
	return files[i], nil
}

// Replace puts new files in place of a skill's. Changed files need
// approval again, so the skill is not used until someone approves them;
// the same files change nothing. A person's skill only they replace.
func (s *Service) Replace(ctx context.Context, id uuid.UUID, in []File) (View, error) {
	return s.replace(ctx, id, "", in)
}

// replace is Replace, for the files of digest was alone unless that is
// empty: assistant.ErrConflict once others are in their place.
func (s *Service) replace(ctx context.Context, id uuid.UUID, was string, in []File) (View, error) {
	p, skill, err := s.managed(ctx, id, rewrite)
	if err != nil {
		return View{}, err
	}
	if was != "" && was != skill.Digest {
		return View{}, fmt.Errorf("%w: the skill changed; read it again", assistant.ErrConflict)
	}
	was = skill.Digest
	manifest, files, err := Parse(in)
	if err != nil {
		return View{}, err
	}
	if digest := Digest(files); digest != skill.Digest {
		skill.Manifest, skill.Digest, skill.Size = manifest, digest, sizeOf(files)
		skill.UpdatedBy, skill.UpdatedAt = p.UserID, s.now()
		ev, err := s.event(ctx, skill)
		if err != nil {
			return View{}, err
		}
		if err := s.store.ReplaceSkill(ctx, skill, was, files, ev); err != nil {
			return View{}, err
		}
		s.record(ctx, audit.SkillReplaced, skill)
	}
	return view(p, skill, files), nil
}

// Approve approves the files of digest, which the caller read: a skill
// that changed since is assistant.ErrConflict. One with scripts only an
// admin approves.
func (s *Service) Approve(ctx context.Context, id uuid.UUID, digest string) (View, error) {
	p, skill, err := s.managed(ctx, id, manage)
	if err != nil {
		return View{}, err
	}
	if digest != skill.Digest {
		return View{}, fmt.Errorf("%w: digest: the skill changed; read it again", assistant.ErrConflict)
	}
	if skill.NeedsAdmin() && !p.ActsAsAdmin() {
		return View{}, assistant.ErrForbidden
	}
	at := s.now()
	if !skill.Approved() {
		ev, err := s.event(ctx, skill)
		if err != nil {
			return View{}, err
		}
		if err := s.store.ApproveSkill(ctx, id, digest, p.UserID, at, ev); err != nil {
			return View{}, err
		}
		skill.ApprovedDigest, skill.ApprovedBy, skill.ApprovedAt = digest, p.UserID, &at
		s.record(ctx, audit.SkillApproved, skill)
	}
	return s.Skill(ctx, id)
}

// Delete removes a skill; runs no longer use it.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	_, skill, err := s.managed(ctx, id, manage)
	if err != nil {
		return err
	}
	ev, err := s.event(ctx, skill)
	if err != nil {
		return err
	}
	if err := s.store.DeleteSkill(ctx, id, ev); err != nil {
		return err
	}
	s.record(ctx, audit.SkillDeleted, skill)
	return nil
}

func view(p identity.Principal, skill Skill, files []File) View {
	return View{Skill: skill, Rights: rights(p, skill), Files: infos(files), Body: Body(files)}
}

func infos(files []File) []FileInfo {
	out := make([]FileInfo, len(files))
	for i, f := range files {
		out[i] = FileInfo{Path: f.Path, Size: len(f.Content)}
	}
	return out
}

func sizeOf(files []File) int64 {
	var n int64
	for _, f := range files {
		n += int64(len(f.Content))
	}
	return n
}

// Writes checks that the caller may write the skill of id, or, for id
// zero, add one bound to scope and owner: assistant.ErrNotFound when they
// may not, so a proposal for it stays hidden from them.
func (s *Service) Writes(ctx context.Context, scope Scope, owner, id uuid.UUID) error {
	if id != uuid.Nil() {
		_, _, err := s.managed(ctx, id, rewrite)
		if errors.Is(err, assistant.ErrForbidden) {
			return assistant.ErrNotFound
		}
		return err
	}
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if scope == ScopePerson && owner != p.UserID {
		return assistant.ErrNotFound
	}
	err = s.Manages(ctx, p, scope, owner)
	if errors.Is(err, assistant.ErrForbidden) || errors.Is(err, assistant.ErrInvalidInput) {
		return assistant.ErrNotFound
	}
	return err
}

// Contents are the files of a skill the caller manages, with their bytes.
func (s *Service) Contents(ctx context.Context, id uuid.UUID) (Skill, []File, error) {
	_, skill, err := s.managed(ctx, id, manage)
	if err != nil {
		return Skill{}, nil, err
	}
	files, err := s.store.Files(ctx, id)
	return skill, files, err
}
