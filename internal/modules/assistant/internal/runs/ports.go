// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Resources are what one run of a worker needs (docs/explanation/agent-tools.md): CPU in
// thousandths of a core, memory in MiB, and its longest run time. A skill
// with scripts registers them in its SKILL.md and they are approved with
// its files.
type Resources struct {
	CPUMillis int
	MemoryMiB int
	Timeout   time.Duration
}

// The resources a skill gets when it declares none, and the least and
// most it may declare.
var (
	DefaultResources = Resources{CPUMillis: 500, MemoryMiB: 512, Timeout: time.Minute}
	MinResources     = Resources{CPUMillis: 100, MemoryMiB: 64, Timeout: time.Second}
	MaxResources     = Resources{CPUMillis: 4000, MemoryMiB: 8192, Timeout: 15 * time.Minute}
)

// SandboxFile is a file put into a sandbox; Script marks it executable.
type SandboxFile struct {
	Path    string
	Content []byte
	Script  bool
}

// SkillScopes are the owners whose skills a run uses besides the
// organization's (docs/explanation/agent-tools.md): a channel run its channel's, a personal run
// the person's, and every run its assistant's. A zero id is no scope.
type SkillScopes struct {
	AssistantID uuid.UUID
	ChannelID   uuid.UUID
	PersonID    uuid.UUID
}

// SkillCard is what a run always knows of a skill: its name and
// description, the digest it was approved by, and for its scripts
// whether it has any, the network it declares and what a run needs.
type SkillCard struct {
	ID          uuid.UUID
	Name        string
	Description string
	Digest      string
	Scripts     bool
	Network     string
	Resources   Resources
	// ReadsAPI says its scripts may read the run's channel through a key
	// made for the run, once the person who asked agreed (metadata.api).
	ReadsAPI bool
}

// Skills are the approved skills a run may use; internal/modules/assistant/internal/skills
// answers it. Its methods check no caller: the run's trigger decides the
// scopes.
type Skills interface {
	// Applicable lists the approved skills of the organization and of the
	// scopes named, one per name: a channel's or a person's before the
	// assistant's before the organization's.
	Applicable(ctx context.Context, s SkillScopes) ([]SkillCard, error)
	// ReadSkill is the body of the skill's SKILL.md for an empty path,
	// else the text of the file at path, from the files the card's digest
	// pins; ErrNotFound when either is gone or changed.
	ReadSkill(ctx context.Context, card SkillCard, path string) (string, error)
	// SkillFiles are the files the card's digest pins, scripts marked;
	// ErrNotFound when the skill is gone or changed.
	SkillFiles(ctx context.Context, card SkillCard) ([]SandboxFile, error)
}

// SkillProposals keeps what a run proposes of skills for people to
// review (propose_skill); the skills' proposals service answers it. It
// checks no caller: the tool offers only the run's own skills and scopes.
type SkillProposals interface {
	ProposeSkill(ctx context.Context, in SkillProposal) (ProposedSkill, error)
	// Recipients are who would be told of in: who may write its skill or
	// scope. The run reads them before it proposes, as what it proposes
	// may carry its conversation to them.
	Recipients(ctx context.Context, in SkillProposal) ([]uuid.UUID, error)
}

// SkillProposal is a change to the skill of a card the run reads
// (SkillID), or a new skill bound to Scope and OwnerID.
type SkillProposal struct {
	SkillID uuid.UUID
	Scope   string
	OwnerID uuid.UUID
	// Files are the files that change or come new, whole; Remove the paths
	// a change removes. A new skill's Files are all of it.
	Files  []ProposedFile
	Remove []string
	Reason string
	// The run that proposes: its assistant, the person who asked (zero
	// for nobody) and its id.
	AssistantID, RequestedBy, RunID uuid.UUID
}

// ProposedFile is a file of a proposal at its path in the skill.
type ProposedFile struct {
	Path    string
	Content string
}

// ProposedSkill is a stored proposal: its id, the skill's name and digest
// as proposed, and how many people were told.
type ProposedSkill struct {
	ID     uuid.UUID
	Name   string
	Digest string
	Told   int
}

// Searcher is the workspace search through chat; *chat.Service answers
// it. Both act for the caller in the context.
type Searcher interface {
	SearchWorkspace(ctx context.Context, q search.WorkspaceQuery) (search.SearchPage, error)
	Citable(ctx context.Context, within uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Callers rebuilds the person who ran a command as they are now, for the
// work role, which reads as them: ErrNotFound once they are disabled or
// gone; identity.Service answers it.
type Callers interface {
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
}
