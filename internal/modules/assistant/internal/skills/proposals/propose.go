// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package proposals

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// ProposeSkill implements runs.SkillProposals: it checks the proposed
// files against the format as an upload is checked (skills.Parse: the
// same bounds of size and files), stores the proposal and tells whoever
// may write the skill, in one transaction. A change is the skill's files
// with in's put in place and removed; one that changes nothing, a change
// of an imported skill, a new skill whose name its scope holds, too many
// waiting, or a scope nobody may write is refused in words the model
// reads (assistant.ErrInvalidInput, ErrConflict, *skills.Invalid).
func (s *Service) ProposeSkill(ctx context.Context, in runs.SkillProposal) (runs.ProposedSkill, error) {
	reason := strings.TrimSpace(in.Reason)
	if reason == "" || utf8.RuneCountInString(reason) > MaxReason {
		return runs.ProposedSkill{}, fmt.Errorf("%w: reason: 1 to %d characters", assistant.ErrInvalidInput, MaxReason)
	}
	p := Proposal{
		ID: uuid.NewV7(), SkillID: in.SkillID, Scope: skills.Scope(in.Scope), OwnerID: in.OwnerID, Reason: reason,
		AssistantID: in.AssistantID, RequestedBy: in.RequestedBy, RunID: in.RunID, CreatedAt: s.Now(),
	}
	var files []skills.File
	var err error
	if in.SkillID != uuid.Nil() {
		files, err = s.changed(ctx, &p, in)
	} else {
		files, err = s.created(ctx, &p, in)
	}
	if err != nil {
		return runs.ProposedSkill{}, err
	}
	waiting, err := s.Store.Pending(ctx, p.SkillID, p.Scope, p.OwnerID)
	if err != nil {
		return runs.ProposedSkill{}, err
	}
	if waiting >= MaxPending {
		return runs.ProposedSkill{}, fmt.Errorf("%w: %d proposals for this wait already; a person decides them first", assistant.ErrConflict, waiting)
	}
	if p.Recipients, err = s.Writer.Writers(ctx, p.Scope, p.OwnerID); err != nil {
		return runs.ProposedSkill{}, err
	}
	if len(p.Recipients) == 0 {
		return runs.ProposedSkill{}, fmt.Errorf("%w: nobody may write a skill there", assistant.ErrInvalidInput)
	}
	told := make([]notify.Message, len(p.Recipients))
	for i, r := range p.Recipients {
		told[i] = notify.Request{
			ID: RequestID(p.ID, r), ActorID: p.AssistantID,
			Recipients: []notify.Recipient{{UserID: r, Source: SourceSkillProposal}},
			Subject:    notify.Subject{Kind: SubjectProposal, ID: p.ID}, Line: proposedLine,
		}
	}
	if err := s.Store.InsertProposal(ctx, p, files, told, event(p, p.Recipients)); err != nil {
		return runs.ProposedSkill{}, err
	}
	return runs.ProposedSkill{ID: p.ID, Name: p.Name, Digest: p.Digest, Told: len(p.Recipients)}, nil
}

// changed fills p for a change of in.SkillID: the skill's files with
// in's in place and the removed ones gone.
func (s *Service) changed(ctx context.Context, p *Proposal, in runs.SkillProposal) ([]skills.File, error) {
	skill, err := s.Skills.Skill(ctx, in.SkillID)
	if err != nil {
		return nil, err
	}
	if skill.Source != nil {
		return nil, fmt.Errorf("%w: an imported skill changes at its server, not here", assistant.ErrInvalidInput)
	}
	current, err := s.Skills.Files(ctx, in.SkillID)
	if err != nil {
		return nil, err
	}
	merged := slices.DeleteFunc(slices.Clone(current), func(f skills.File) bool {
		return slices.Contains(in.Remove, f.Path) || slices.ContainsFunc(in.Files, func(n runs.ProposedFile) bool { return n.Path == f.Path })
	})
	merged = append(merged, filesOf(in.Files)...)
	manifest, files, err := skills.Parse(merged)
	if err != nil {
		return nil, err
	}
	p.Digest, p.Size = skills.Digest(files), size(files)
	if p.Digest == skill.Digest {
		return nil, fmt.Errorf("%w: the files are the skill's as it is", assistant.ErrInvalidInput)
	}
	p.Scope, p.OwnerID, p.Name, p.BaseDigest = skill.Scope, skill.OwnerID, manifest.Name, skill.Digest
	return files, nil
}

// created fills p for a new skill of in's scope.
func (s *Service) created(ctx context.Context, p *Proposal, in runs.SkillProposal) ([]skills.File, error) {
	switch p.Scope {
	case skills.ScopeOrganization:
		p.OwnerID = uuid.Nil()
	case skills.ScopeChannel, skills.ScopePerson, skills.ScopeAssistant:
		if p.OwnerID == uuid.Nil() {
			return nil, fmt.Errorf("%w: scope: no owner", assistant.ErrInvalidInput)
		}
	default:
		return nil, fmt.Errorf("%w: scope: organization, channel, person or assistant", assistant.ErrInvalidInput)
	}
	if p.Scope == skills.ScopeChannel {
		// A direct or encrypted conversation binds no skills
		// (skills.Service.Manages); Writers refuses it.
		if _, err := s.Writer.Writers(ctx, p.Scope, p.OwnerID); err != nil {
			return nil, err
		}
	}
	manifest, files, err := skills.Parse(filesOf(in.Files))
	if err != nil {
		return nil, err
	}
	var owners []uuid.UUID
	if p.Scope != skills.ScopeOrganization {
		owners = []uuid.UUID{p.OwnerID}
	}
	there, err := s.Skills.Skills(ctx, p.Scope, owners)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(there, func(k skills.Skill) bool { return k.Name == manifest.Name }) {
		return nil, fmt.Errorf("%w: a skill named %s exists there; propose a change to it instead", assistant.ErrConflict, manifest.Name)
	}
	p.Name, p.Digest, p.Size = manifest.Name, skills.Digest(files), size(files)
	return files, nil
}

// Recipients implements runs.SkillProposals: who may write what in
// proposes to change or add (skills.Service.Writers), who are told of it.
// A channel that binds no skills, direct or end-to-end encrypted, is
// refused (assistant.ErrInvalidInput).
func (s *Service) Recipients(ctx context.Context, in runs.SkillProposal) ([]uuid.UUID, error) {
	scope, owner := skills.Scope(in.Scope), in.OwnerID
	if in.SkillID != uuid.Nil() {
		skill, err := s.Skills.Skill(ctx, in.SkillID)
		if err != nil {
			return nil, err
		}
		scope, owner = skill.Scope, skill.OwnerID
	}
	if scope == skills.ScopeOrganization {
		owner = uuid.Nil()
	}
	return s.Writer.Writers(ctx, scope, owner)
}

// event is skill_proposal.updated for the people named.
func event(p Proposal, people []uuid.UUID) assistant.Event {
	topics := make([]string, 0, len(people))
	for _, id := range people {
		topics = append(topics, chat.UserTopic(id))
	}
	slices.Sort(topics)
	return assistant.Event{
		Type: assistant.SkillProposalUpdated, ID: p.ID, Scope: string(p.Scope), OwnerID: p.OwnerID, Topics: slices.Compact(topics),
	}
}

func filesOf(in []runs.ProposedFile) []skills.File {
	out := make([]skills.File, len(in))
	for i, f := range in {
		out[i] = skills.File{Path: f.Path, Content: []byte(f.Content)}
	}
	return out
}

func size(files []skills.File) int64 {
	var n int64
	for _, f := range files {
		n += int64(len(f.Content))
	}
	return n
}
