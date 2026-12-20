// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package proposals

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
)

// List lists the waiting proposals the caller decides: of a skill they
// may write, or new where they may add one, newest first. The store
// picks those they were told of, or as an admin every one an admin may
// write; each is checked again, as owners change.
func (s *Service) List(ctx context.Context) ([]Proposal, error) {
	caller, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	if !caller.Allows(identity.ScopeSkillRead) {
		return []Proposal{}, nil
	}
	all, err := s.Store.ProposalsFor(ctx, caller.UserID, caller.ActsAsAdmin(), maxListed)
	if err != nil {
		return nil, err
	}
	type target struct {
		scope        skills.Scope
		owner, skill uuid.UUID
	}
	writes := map[target]bool{}
	out := []Proposal{}
	for _, p := range all {
		t := target{p.Scope, p.OwnerID, p.SkillID}
		ok, known := writes[t]
		if !known {
			err := s.Writer.Writes(ctx, p.Scope, p.OwnerID, p.SkillID)
			if err != nil && !errors.Is(err, assistant.ErrNotFound) {
				return nil, err
			}
			ok = err == nil
			writes[t] = ok
		}
		if ok {
			out = append(out, p)
		}
	}
	return out, nil
}

// Details are a proposal with each path of the skill as proposed and as
// it is now.
type Details struct {
	Proposal
	// SkillDigest is the digest of the skill's files now, which the
	// Current sides hold; empty for a new skill.
	SkillDigest string
	Files       []Compared
}

// Compared is one path of either side; a side that lacks it is nil, an
// empty file is empty but not nil.
type Compared struct {
	Path              string
	Proposed, Current []byte
}

// Get is a proposal the caller decides, every file compared with the
// skill's now.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Details, error) {
	p, err := s.decided(ctx, id)
	if err != nil {
		return Details{}, err
	}
	proposed, err := s.Store.Files(ctx, id)
	if err != nil {
		return Details{}, err
	}
	d := Details{Proposal: p}
	var current []skills.File
	if p.SkillID != uuid.Nil() {
		var skill skills.Skill
		if skill, current, err = s.Writer.Contents(ctx, p.SkillID); err != nil {
			return Details{}, err
		}
		d.SkillDigest = skill.Digest
	}
	d.Files = compare(proposed, current)
	return d, nil
}

// compare pairs the files of both sides by path, in path order.
func compare(proposed, current []skills.File) []Compared {
	byPath := map[string]*Compared{}
	var paths []string
	side := func(f skills.File) *Compared {
		c, ok := byPath[f.Path]
		if !ok {
			c = &Compared{Path: f.Path}
			byPath[f.Path] = c
			paths = append(paths, f.Path)
		}
		return c
	}
	for _, f := range proposed {
		side(f).Proposed = append([]byte{}, f.Content...)
	}
	for _, f := range current {
		side(f).Current = append([]byte{}, f.Content...)
	}
	slices.Sort(paths)
	out := make([]Compared, len(paths))
	for i, path := range paths {
		out[i] = *byPath[path]
	}
	return out
}

// Acceptance is how the caller accepts: the digest of the skill they
// compared with (a change), and the files as they edited them, all of
// them, or nil for the proposed ones.
type Acceptance struct {
	SkillDigest string
	Files       []skills.File
}

// Accept writes the proposal's skill through the skills service as the
// caller, approves it when they may (a skill with scripts waits for an
// admin), and ends the proposal. A change whose skill changed since the
// caller compared is assistant.ErrConflict; files the format refuses are
// *skills.Invalid, and the proposal waits on.
func (s *Service) Accept(ctx context.Context, id uuid.UUID, a Acceptance) (skills.View, error) {
	if err := deciding(ctx); err != nil {
		return skills.View{}, err
	}
	p, err := s.decided(ctx, id)
	if err != nil {
		return skills.View{}, err
	}
	files, edited := a.Files, a.Files != nil
	if !edited {
		if files, err = s.Store.Files(ctx, id); err != nil {
			return skills.View{}, err
		}
	}
	v, err := s.write(ctx, p, a.SkillDigest, files)
	if err != nil {
		return skills.View{}, err
	}
	details := map[string]string{"skill": v.ID.String(), "edited": fmt.Sprint(edited), "written": v.Digest}
	if err := s.end(ctx, p, audit.SkillProposalAccepted, details); err != nil {
		return skills.View{}, err
	}
	if v.CanApprove {
		return s.Writer.Approve(ctx, v.ID, v.Digest)
	}
	return v, nil
}

// write writes p's skill as files: a change replaces the skill's files
// while it is still the one of digest, a new skill is created.
func (s *Service) write(ctx context.Context, p Proposal, digest string, files []skills.File) (skills.View, error) {
	if p.SkillID == uuid.Nil() {
		return s.Writer.Create(ctx, skills.NewSkill{Scope: p.Scope, OwnerID: p.OwnerID, Files: files})
	}
	skill, _, err := s.Writer.Contents(ctx, p.SkillID)
	if err != nil {
		return skills.View{}, err
	}
	if digest != skill.Digest {
		return skills.View{}, fmt.Errorf("%w: skillDigest: the skill changed; compare again", assistant.ErrConflict)
	}
	return s.Writer.Replace(ctx, p.SkillID, files)
}

// Reject deletes a proposal the caller decides, with its files.
func (s *Service) Reject(ctx context.Context, id uuid.UUID) error {
	if err := deciding(ctx); err != nil {
		return err
	}
	p, err := s.decided(ctx, id)
	if err != nil {
		return err
	}
	return s.end(ctx, p, audit.SkillProposalRejected, nil)
}

// decided loads a proposal the caller decides; any other is
// assistant.ErrNotFound, so ids reveal nothing.
func (s *Service) decided(ctx context.Context, id uuid.UUID) (Proposal, error) {
	caller, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Proposal{}, err
	}
	if !caller.Allows(identity.ScopeSkillRead) {
		return Proposal{}, assistant.ErrNotFound
	}
	p, err := s.Store.Proposal(ctx, id)
	if err != nil {
		return Proposal{}, err
	}
	if err := s.Writer.Writes(ctx, p.Scope, p.OwnerID, p.SkillID); err != nil {
		return Proposal{}, err
	}
	return p, nil
}

// end deletes p as the caller decided it, tells the people told of it
// and the caller, and records the decision: its target and digest, never
// its files or reason.
func (s *Service) end(ctx context.Context, p Proposal, action audit.Action, more map[string]string) error {
	caller, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if err := s.Store.DeleteProposal(ctx, p.ID, event(p, append(slices.Clone(p.Recipients), caller.UserID))); err != nil {
		return err
	}
	if s.Audit == nil {
		return nil
	}
	details := map[string]string{
		"scope": string(p.Scope), "name": p.Name, "digest": p.Digest, "assistant": p.AssistantID.String(),
	}
	if p.Scope != skills.ScopeOrganization {
		details["owner"] = p.OwnerID.String()
	}
	if p.SkillID != uuid.Nil() {
		details["skill"] = p.SkillID.String()
	}
	maps.Copy(details, more)
	s.Audit.Record(ctx, audit.Entry{Action: action, Target: "skill_proposals/" + p.ID.String(), Actor: caller.UserID, KeyID: caller.KeyID, Details: details})
	return nil
}

// deciding refuses a key without skill:write: a decision writes or drops
// a skill's proposal.
func deciding(ctx context.Context) error {
	caller, err := identity.PrincipalFrom(ctx)
	if err == nil {
		_, err = caller.Doing(identity.ScopeSkillWrite)
	}
	return err
}
