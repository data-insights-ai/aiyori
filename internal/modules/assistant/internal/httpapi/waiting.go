// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills/proposals"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// Proposals are the skills assistants propose and the tool calls that wait
// for the person who asked, as notify lists them (Provides.Proposals);
// the skills' and the hooks' services decide them by their rules.
type Proposals struct{ h *Handlers }

var _ waiting.Source = Proposals{}

// Proposals is the module's source of what waits for a person.
func (h *Handlers) Proposals() Proposals { return Proposals{h} }

// Kinds implements waiting.Source.
func (Proposals) Kinds() []waiting.Kind {
	return []waiting.Kind{waiting.KindSkill, waiting.KindToolCall}
}

// Scopes implements waiting.Source. Approving a call needs
// assistant-confirmation:write on top, which nothing stands in for (docs/explanation/trust-rules.md).
func (Proposals) Scopes() waiting.Scopes {
	return waiting.Scopes{
		Read:  []string{identity.ScopeSkillRead, identity.ScopeAssistantRead},
		Write: []string{identity.ScopeSkillWrite, identity.ScopeAssistantWrite},
	}
}

// Waiting implements waiting.Source. Both lists are short (a hundred
// calls, the skills' proposals bounded), so they are read whole and cut
// here.
func (s Proposals) Waiting(ctx context.Context, l waiting.Listing) ([]waiting.Proposal, error) {
	var all []waiting.Proposal
	switch l.Kind {
	case waiting.KindSkill:
		if l.ChannelID != (uuid.UUID{}) || s.h.proposals == nil {
			return nil, nil // a skill is in no conversation
		}
		list, err := s.h.proposals.List(ctx)
		if err != nil {
			return nil, err
		}
		for _, p := range list {
			all = append(all, skillWaiting(p, toProposal(p)))
		}
	case waiting.KindToolCall:
		list, err := s.calls(ctx)
		if err != nil {
			return nil, err
		}
		for _, c := range list {
			if l.ChannelID == (uuid.UUID{}) || c.Job.ChannelID == l.ChannelID {
				all = append(all, callWaiting(c))
			}
		}
	}
	return page(all, l), nil
}

// calls are the caller's calls that wait; a key without assistant:read
// lists none, as it read none before. Handlers built without the hooks
// or the skills' proposals (a test of the other) list none of them.
func (s Proposals) calls(ctx context.Context) ([]runs.Confirmation, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || !p.Allows(identity.ScopeAssistantRead) || s.h.hooks == nil {
		return nil, err
	}
	return s.h.hooks.Confirmations(ctx)
}

// page is the part of all, sorted, that l asks for.
func page(all []waiting.Proposal, l waiting.Listing) []waiting.Proposal {
	slices.SortFunc(all, func(a, b waiting.Proposal) int {
		if waiting.KeyOf(a).Before(waiting.KeyOf(b)) {
			return -1
		}
		return 1
	})
	if l.After != nil {
		all = slices.DeleteFunc(all, func(p waiting.Proposal) bool { return !l.After.Before(waiting.KeyOf(p)) })
	}
	return all[:min(len(all), l.Limit)]
}

// Proposal implements waiting.Source: a skill's with its files compared,
// or a call.
func (s Proposals) Proposal(ctx context.Context, id uuid.UUID) (waiting.Proposal, bool, error) {
	if s.h.proposals != nil {
		d, err := s.h.proposals.Get(ctx, id)
		if err == nil {
			return skillWaiting(d.Proposal, toSkillDetails(d)), true, nil
		}
		if !errors.Is(err, assistant.ErrNotFound) {
			return waiting.Proposal{}, false, err
		}
	}
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || !p.Allows(identity.ScopeAssistantRead) || s.h.hooks == nil {
		return waiting.Proposal{}, false, err
	}
	c, err := s.h.hooks.Pending(ctx, id)
	if errors.Is(err, assistant.ErrNotFound) {
		return waiting.Proposal{}, false, nil
	}
	if err != nil {
		return waiting.Proposal{}, false, err
	}
	return callWaiting(c), true, nil
}

// Accept implements waiting.Source: a skill is written as proposed or as
// edited (a SkillProposalAcceptance); a call runs, or a question is
// answered (an AssistantConfirmationAcceptance).
func (s Proposals) Accept(ctx context.Context, p waiting.Proposal, edits []byte) (any, error) {
	if p.Kind == waiting.KindSkill {
		return s.acceptSkill(ctx, p.ID, edits)
	}
	if edits == nil {
		return nil, fmt.Errorf("%w: edits: callHash: the call as it was shown", assistant.ErrInvalidInput)
	}
	b, err := api.DecodeAs[api.AgentConfirmationAcceptance]("AgentConfirmationAcceptance", edits, assistant.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	var c runs.Confirmation
	switch {
	case b.Answer != nil && b.ReadChannel != nil && *b.ReadChannel:
		err = fmt.Errorf("%w: readChannel: not with an answer", assistant.ErrInvalidInput)
	case b.Answer != nil:
		c, err = s.h.hooks.Answer(ctx, p.ID, b.CallHash, *b.Answer)
	default:
		c, err = s.h.hooks.Decide(ctx, p.ID, b.CallHash, true, b.ReadChannel != nil && *b.ReadChannel, alwaysOf(b))
	}
	if err != nil {
		return nil, err
	}
	return toConfirmation(c), nil
}

func (s Proposals) acceptSkill(ctx context.Context, id uuid.UUID, edits []byte) (any, error) {
	b, err := api.DecodeAs[api.SkillProposalAcceptance]("SkillProposalAcceptance", edits, assistant.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	var a proposals.Acceptance
	if b.SkillDigest != nil {
		a.SkillDigest = *b.SkillDigest
	}
	if b.Files != nil {
		// An empty list is refused as an upload without files is.
		a.Files, err = filesOf(b.Files, nil)
		if a.Files == nil {
			a.Files = []skills.File{}
		}
	}
	var v skills.View
	if err == nil {
		v, err = s.h.proposals.Accept(ctx, id, a)
	}
	if invalid, ok := errors.AsType[*skills.Invalid](err); ok {
		return nil, &waiting.Refused{Reason: string(invalid.Reason), Where: invalid.Where, Detail: invalid.Error()}
	}
	if err != nil {
		return nil, err
	}
	return toDetails(v), nil
}

// Reject implements waiting.Source: a skill's proposal is deleted, a call
// refused or a question declined.
func (s Proposals) Reject(ctx context.Context, p waiting.Proposal) error {
	if p.Kind == waiting.KindSkill {
		return s.h.proposals.Reject(ctx, p.ID)
	}
	c, err := s.h.hooks.Pending(ctx, p.ID)
	if err != nil {
		return err
	}
	// A no needs no proof of what was shown: it lets the assistant do
	// nothing.
	_, err = s.h.hooks.Decide(ctx, p.ID, c.Call.Hash(), false, false, nil)
	return err
}

func skillWaiting(p proposals.Proposal, details any) waiting.Proposal {
	return waiting.Proposal{
		ID: p.ID, Kind: waiting.KindSkill, ProposedBy: p.AssistantID, CreatedAt: p.CreatedAt, Decidable: true, Details: details,
	}
}

func callWaiting(c runs.Confirmation) waiting.Proposal {
	return waiting.Proposal{
		ID: c.ID, Kind: waiting.KindToolCall, ProposedBy: c.Job.AssistantID, ChannelID: c.Job.ChannelID, ThreadRootID: c.Job.ThreadRootID,
		MessageID: c.Job.ReplyID, CreatedAt: c.CreatedAt, ExpiresAt: c.ExpiresAt, Decidable: true, Details: toConfirmation(c),
	}
}

func toSkillDetails(d proposals.Details) api.SkillProposalDetails {
	files := make([]api.SkillProposalFile, len(d.Files))
	for i, f := range d.Files {
		files[i] = api.SkillProposalFile{Path: f.Path}
		if f.Proposed != nil {
			files[i].Proposed = &f.Proposed
		}
		if f.Current != nil {
			files[i].Current = &f.Current
		}
	}
	return api.SkillProposalDetails{Proposal: toProposal(d.Proposal), SkillDigest: optional(d.SkillDigest), Files: files}
}
