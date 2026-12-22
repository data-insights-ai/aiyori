// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package applying previews and applies a template (docs/explanation/templates.md,
// "Applying", "Applied templates"): each part runs its own operation as
// the applier, with the applier's rights and, with an API key, that
// operation's scope; a template adds no permission of its own. What was
// applied is one row of templates.applied, read back by its owner, its
// applier or, without owner, the admins.
package applying

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Templates are the module's definitions (templates.Service).
type Templates interface {
	Definition(ctx context.Context, id string) (definition.Definition, error)
	Catalog() definition.Catalog
}

// Assistants are the assistant module's operations an assistant part and
// a skill part run (createAssistant, createSkill, approveSkill).
type Assistants interface {
	Assistant(ctx context.Context, id uuid.UUID) (assistant.Assistant, error)
	CheckNew(ctx context.Context, in assistant.NewAssistant) error
	Create(ctx context.Context, in assistant.NewAssistant) (assistant.Assistant, error)
	SetDisabled(ctx context.Context, id uuid.UUID, disabled bool) (assistant.Assistant, error)
	Models(ctx context.Context, embedding bool) ([]assistant.ModelOption, error)
	SkillParts() assistant.SkillParts
}

// Channels are chat's membership operations a membership part runs
// (addChannelMember) and its undoing: TakeBackAdd removes only the
// membership this applier's add created, never one that was there
// before or was added again since.
type Channels interface {
	MayAddMember(ctx context.Context, channelID, userID, owner uuid.UUID) (bool, error)
	AddNewMember(ctx context.Context, channelID, userID uuid.UUID) (chat.Member, bool, error)
	TakeBackAdd(ctx context.Context, channelID, userID uuid.UUID, joinedAt time.Time) error
}

// Workflows are the workflows module's operations a workflow part runs
// (validateWorkflow, createWorkflow) and its undoing.
type Workflows interface {
	Validate(ctx context.Context, r workflows.Request) (workflows.Validation, error)
	MayCreate(ctx context.Context, r workflows.Request) error
	Create(ctx context.Context, r workflows.Request) (workflows.Workflow, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

// Store keeps the applied templates; internal/postgres implements it. A
// lookup that finds nothing returns templates.ErrNotFound.
type Store interface {
	// Insert stores a and writes ev in its transaction.
	Insert(ctx context.Context, a Applied, ev templates.AppliedEvent) error
	// Delete deletes the applied template id and writes ev in its
	// transaction; one not there is templates.ErrNotFound.
	Delete(ctx context.Context, id uuid.UUID, ev templates.AppliedEvent) error
	Applied(ctx context.Context, id uuid.UUID) (Applied, error)
	// Visible lists, newest first, up to limit applied templates with an
	// id below before (zero: from the newest) that viewer owns or applied
	// and, with admin, those without owner.
	Visible(ctx context.Context, viewer uuid.UUID, admin bool, before uuid.UUID, limit int) ([]Applied, error)
	// OwnedBy lists those a person owns, oldest first.
	OwnedBy(ctx context.Context, person uuid.UUID) ([]Applied, error)
	// ErasePerson deletes those a person owns and takes them off those
	// they applied.
	ErasePerson(ctx context.Context, person uuid.UUID) error
}

// Audit records what applying did, by identifiers.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Ports are what applying needs.
type Ports struct {
	Templates  Templates
	Assistants Assistants
	Channels   Channels
	Workflows  Workflows
	Store      Store
	Audit      Audit
	Now        func() time.Time
}

// Service previews and applies templates.
type Service struct{ p Ports }

// NewService returns the service on p; Now defaults to time.Now.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	return &Service{p: p}
}

// Choice is the template's assistant: an existing one (ID), or a new one
// of Owner on Provider's Model.
type Choice struct {
	ID       uuid.UUID
	Owner    assistant.Owner
	Provider string
	Model    string
}

// Request is what a template is previewed and applied with. Version and
// SkillDigests (by part index) are the preview's, which applying names.
type Request struct {
	TemplateID   string
	Version      int
	Values       map[string]any
	Assistant    Choice
	SkillDigests map[int]string
}

// Preview is what applying would create, part by part, in the order it
// would; with Problems in the values it has no parts.
type Preview struct {
	TemplateID string
	Version    int
	Problems   []templates.Problem
	Parts      []PartPreview
}

// Applicable reports whether applying would go ahead: no value has a
// problem and no part is refused.
func (p Preview) Applicable() bool {
	if len(p.Problems) > 0 {
		return false
	}
	for _, part := range p.Parts {
		if part.Refusal != nil {
			return false
		}
	}
	return true
}

// PartPreview is one part as applying would create it.
type PartPreview struct {
	Index int
	Kind  string
	// Assistant is an assistant part's.
	Assistant *AssistantPreview
	// ChannelID is a membership's or a workflow's channel.
	ChannelID uuid.UUID
	// AlreadyMember is a membership the assistant has already.
	AlreadyMember bool
	Workflow      *WorkflowPreview
	Skill         *SkillPreview
	// Refusal is why the part's operation would refuse the caller.
	Refusal *Refusal
}

// AssistantPreview is the assistant applying creates or uses.
type AssistantPreview struct {
	// ID is an existing assistant's; zero for a new one.
	ID           uuid.UUID
	DisplayName  string
	Instructions string
	// Keeps says an existing assistant keeps its own instructions.
	Keeps    bool
	Provider string
	Model    string
	// Keyed says a key of the provider is in place for the caller.
	Keyed bool
}

// WorkflowPreview is a workflow as applying creates it.
type WorkflowPreview struct {
	Name       string
	Definition []byte
	Payers     []workflows.Payer
}

// SkillPreview is a skill as applying creates it.
type SkillPreview struct {
	Files  []File
	Digest string
	// Approves says applying approves it, as the caller could by hand.
	Approves bool
}

// File is one file of a skill.
type File struct{ Path, Content string }

// RefusalCode is the kind of a part's refusal.
type RefusalCode string

// The refusals, by the status the part's operation answers with.
const (
	RefusedForbidden RefusalCode = "forbidden"
	RefusedNotFound  RefusalCode = "notFound"
	RefusedConflict  RefusalCode = "conflict"
	RefusedInvalid   RefusalCode = "invalid"
)

// Refusal is why a part's operation would refuse the caller: the
// operation's error, and for a workflow the problems validateWorkflow
// lists, at their paths below the definition's part.
type Refusal struct {
	Code     RefusalCode
	Err      error
	Problems []templates.Problem
}

// Applied is an applied template: what it was applied from and with, by
// whom, whose it is and what each part created.
type Applied struct {
	ID         uuid.UUID
	TemplateID string
	Source     templates.Source
	Version    int
	Values     map[string]any
	// AppliedBy is zero once the applier's account was deleted.
	AppliedBy uuid.UUID
	// OwnerID is the person it belongs to, the owner of its assistant;
	// zero for the organization's.
	OwnerID   uuid.UUID
	AppliedAt time.Time
	Parts     []AppliedPart
}

// event is a's change for the screens that list it.
func (a Applied) event() templates.AppliedEvent {
	return templates.AppliedEvent{AppliedID: a.ID, OwnerID: a.OwnerID, AppliedBy: a.AppliedBy}
}

// AppliedPart is what one part created or used.
type AppliedPart struct {
	Index int    `json:"index"`
	Kind  string `json:"kind"`
	// ID is the assistant, a membership's channel, the workflow or the
	// skill.
	ID uuid.UUID `json:"id"`
	// Created is false for an existing assistant and for a membership the
	// assistant had already: removing the applied template leaves them.
	Created bool `json:"created"`
	// Approved is a skill applying approved.
	Approved bool `json:"approved,omitempty"`
	// Joined is when the membership applying created began: taking it
	// back names it, so a later membership of the same assistant stays.
	Joined *time.Time `json:"joined,omitempty"`
	// Hash is the content as written, for updating (docs/explanation/templates.md).
	Hash string `json:"hash"`
}
