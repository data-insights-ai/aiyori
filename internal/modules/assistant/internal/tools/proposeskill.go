// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// ProposeSkillTool is the name of the tool that proposes a change to a
// skill or a new skill. It only proposes: nothing of it is used until a
// person who may write the skill accepts it, so it does not count as
// writing.
const ProposeSkillTool = "propose_skill"

// The bounds of one propose_skill call: the files it gives and removes,
// and one file's characters. The proposal as a whole is checked as an
// upload is (skills.Parse).
const (
	maxProposedFiles = 20
	maxProposedFile  = 100000
)

// proposeSkillDescription tells the model when to propose and what makes
// a skill good; the people who decide read the reason.
const proposeSkillDescription = "Propose a change to one of your skills, or a new skill, for the person who manages it to review. " +
	"Nothing changes until they accept it; they may edit or reject it. " +
	"Propose after a task where a skill you followed was wrong, unclear or missing a step, when the person corrected how you did something a skill covers, " +
	"or when you did a task that will come again and no skill covers it. Do not propose for a one-off request, a matter of taste, or before the task is done. " +
	"For a change name the skill and give only the files that change, each whole as it should read, and the paths to remove. " +
	"A good skill: SKILL.md starts with frontmatter " +
	"(name: lowercase words with hyphens, as the folder; description: what it does and when to use it, in one or two sentences); " +
	"its body gives short ordered steps a reader can check, the person's corrections as rules, and an example of input and output; " +
	"longer material goes into files under references/ that the body names. Keep it general: " +
	"no personal data, secrets or text of this conversation the skill does not need. " +
	"reason says in one or two sentences what went wrong or was missing."

// proposalProperties are the inputs of propose_skill: the skills it may
// change by names and the scopes a new one may go to by scopeNames.
func proposalProperties(names, scopeNames []any) map[string]any {
	properties := map[string]any{
		"scope": map[string]any{
			"type": "string", "enum": scopeNames,
			"description": "Where a new skill goes: this channel, the person who asked, you (assistant) or the whole organization; leave out for a change",
		},
		"files": map[string]any{"type": "array", "maxItems": maxProposedFiles, "items": ObjectSchema(map[string]any{
			"path": map[string]any{
				"type": "string", "minLength": 1, "maxLength": 255,
				"description": "The file's path in the skill, such as SKILL.md or references/guide.md",
			},
			"content": map[string]any{"type": "string", "maxLength": maxProposedFile, "description": "The whole file as it should read"},
		}, "path", "content")},
		"remove": map[string]any{
			"type": "array", "maxItems": maxProposedFiles,
			"items":       map[string]any{"type": "string", "maxLength": 255},
			"description": "Paths a change removes",
		},
		"reason": map[string]any{"type": "string", "minLength": 1, "maxLength": 500, "description": "What went wrong or was missing, in one or two sentences"},
	}
	if len(names) > 0 {
		properties["skill"] = map[string]any{"type": "string", "enum": names, "description": "The skill to change; leave out for a new skill"}
	}
	return properties
}

// offerProposals adds propose_skill to tools for a run a person asked
// for: a change to the skills of cards, which the run reads, or a new
// skill of the run's scopes whose writers all read the conversation or
// that the asker writes. A proposal may carry the conversation to the
// skill's writers, so a call asks the person first when one of them does
// not read it, and after any tool result, which may steer the model.
// Without proposals, for a key without skill:write, or when the chain
// hides it, tools stays as it is.
func offerProposals(ctx context.Context, p runs.SkillProposals, scopes runs.SkillScopes, run ToolRun, cards []runs.SkillCard) {
	if p == nil || !run.Asker.Allows(identity.ScopeSkillWrite) || !run.Chain.Offers(ProposeSkillTool) {
		return
	}
	places := placesOf(ctx, p, scopes, run)
	if len(places) == 0 && len(cards) == 0 {
		return
	}
	names := make([]any, len(cards))
	for i, c := range cards {
		names[i] = c.Name
	}
	scopeNames := make([]any, 0, len(places))
	for _, s := range []string{"channel", "person", "assistant", "organization"} {
		if _, ok := places[s]; ok {
			scopeNames = append(scopeNames, s)
		}
	}
	run.Tools[ProposeSkillTool] = Tool{
		Spec: runs.ToolSpec{
			Name: ProposeSkillTool, Description: proposeSkillDescription,
			Schema: ObjectSchema(proposalProperties(names, scopeNames), "files", "reason"),
		},
		Needs:              identity.ScopeSkillWrite,
		Group:              runs.GroupSkills,
		ConfirmAfterResult: true,
		Prepare: func(ctx context.Context, c *runs.ToolCall) (ToolArgs, error) {
			args, err := proposalArgs(c, cards, places, run)
			if err != nil {
				return ToolArgs{}, err
			}
			told, err := p.Recipients(ctx, args.proposal)
			if err != nil {
				return ToolArgs{}, refusal{"Not proposed: " + err.Error()}
			}
			args.Confirm = !run.reads(told)
			return args, nil
		},
		Run: func(ctx context.Context, args ToolArgs) (ToolOutput, error) {
			return proposeSkill(ctx, p, run, args)
		},
	}
}

// placesOf are the scopes a new skill of the run may be bound to, with
// their owners, of the run's channel or person, its assistant and the
// organization: those whose writers all read the conversation, or that
// the asker writes. A scope nobody may write, or one that binds no
// skills (a direct or encrypted channel), is left out.
func placesOf(ctx context.Context, p runs.SkillProposals, s runs.SkillScopes, run ToolRun) map[string]uuid.UUID {
	all := map[string]uuid.UUID{"organization": uuid.Nil()}
	if s.AssistantID != uuid.Nil() {
		all["assistant"] = s.AssistantID
	}
	if s.ChannelID != uuid.Nil() {
		all["channel"] = s.ChannelID
	}
	if s.PersonID != uuid.Nil() {
		all["person"] = s.PersonID
	}
	out := map[string]uuid.UUID{}
	for scope, owner := range all {
		writers, err := p.Recipients(ctx, runs.SkillProposal{Scope: scope, OwnerID: owner})
		if err == nil && len(writers) > 0 && (run.reads(writers) || slices.Contains(writers, run.RequestedBy)) {
			out[scope] = owner
		}
	}
	return out
}

// proposalArgs parses a propose_skill call: a skill of the run's cards
// by name, or a scope of the run's. Hooks match skills/<name> for a
// change and skills/<scope> for a new skill.
func proposalArgs(c *runs.ToolCall, cards []runs.SkillCard, places map[string]uuid.UUID, run ToolRun) (ToolArgs, error) {
	raw, err := json.Marshal(c.Input)
	if err != nil {
		return ToolArgs{}, ErrToolInput
	}
	var in struct {
		Skill  string              `json:"skill"`
		Scope  string              `json:"scope"`
		Files  []runs.ProposedFile `json:"files"`
		Remove []string            `json:"remove"`
		Reason string              `json:"reason"`
	}
	if json.Unmarshal(raw, &in, json.MatchCaseInsensitiveNames(true)) != nil ||
		len(in.Files) > maxProposedFiles || len(in.Remove) > maxProposedFiles ||
		slices.ContainsFunc(in.Files, func(f runs.ProposedFile) bool { return len(f.Content) > 4*maxProposedFile }) {
		return ToolArgs{}, ErrToolInput
	}
	p := runs.SkillProposal{
		Files: in.Files, Remove: in.Remove, Reason: in.Reason,
		AssistantID: run.AssistantID, RequestedBy: run.RequestedBy, RunID: run.RunID,
	}
	if in.Skill != "" {
		i := slices.IndexFunc(cards, func(card runs.SkillCard) bool { return card.Name == in.Skill })
		if i < 0 {
			return ToolArgs{}, errNoSkill
		}
		p.SkillID = cards[i].ID
		return ToolArgs{proposal: p, Targets: []string{"skills/" + in.Skill}}, nil
	}
	owner, ok := places[in.Scope]
	if !ok || len(in.Remove) > 0 || len(in.Files) == 0 {
		return ToolArgs{}, refusal{"A new skill needs a scope of this run and its files, SKILL.md among them; a change names its skill."}
	}
	p.Scope, p.OwnerID = in.Scope, owner
	return ToolArgs{proposal: p, Targets: []string{"skills/" + in.Scope}}, nil
}

// proposeSkill stores the proposal and records it as the tool's own
// entry, as it acts outside the API: the run, its target and the
// proposal's digest, never its files or reason.
func proposeSkill(ctx context.Context, p runs.SkillProposals, run ToolRun, args ToolArgs) (ToolOutput, error) {
	stored, err := p.ProposeSkill(ctx, args.proposal)
	if err != nil {
		if errors.Is(err, assistant.ErrInvalidInput) || errors.Is(err, assistant.ErrConflict) || errors.Is(err, assistant.ErrNotFound) {
			return ToolOutput{}, refusal{"Not proposed: " + err.Error()}
		}
		return ToolOutput{}, err
	}
	details := map[string]string{
		"requestedBy": run.RequestedBy.String(), audit.Run: run.RunID.String(), "channel": run.ChannelID.String(), "trigger": string(run.Trigger),
		"payer": string(run.Payer), "name": stored.Name, "digest": stored.Digest,
	}
	if args.proposal.SkillID != uuid.Nil() {
		details["skill"] = args.proposal.SkillID.String()
	} else {
		details["scope"] = args.proposal.Scope
	}
	run.Audit.Record(ctx, audit.Entry{
		Action: audit.SkillProposalCreated, Target: "skill_proposals/" + stored.ID.String(), Actor: run.AssistantID, Details: details,
	})
	return Plain(fmt.Sprintf("Proposed %s. The skill stays as it is until a person who manages it accepts the proposal (%d told).", stored.Name, stored.Told)), nil
}
