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
	"log/slog"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/labels"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Templates are the module's definitions (templates.Service).
type Templates interface {
	// Definition is the template of id and where it comes from, for a
	// caller who may apply it.
	Definition(ctx context.Context, id string) (definition.Definition, templates.Source, error)
	Catalog() definition.Catalog
}

// Assistants are the assistant module's operations an assistant part and
// a skill part run (createAssistant, createSkill, approveSkill).
type Assistants interface {
	Assistant(ctx context.Context, id uuid.UUID) (assistant.Assistant, error)
	CheckNew(ctx context.Context, in assistant.NewAssistant) error
	Create(ctx context.Context, in assistant.NewAssistant) (assistant.Assistant, error)
	Managed(ctx context.Context, id uuid.UUID) (assistant.Assistant, error)
	Update(ctx context.Context, id uuid.UUID, c assistant.Change) (assistant.Assistant, error)
	SetDisabled(ctx context.Context, id uuid.UUID, disabled bool) (assistant.Assistant, error)
	Models(ctx context.Context, embedding bool) ([]assistant.ModelOption, error)
	SkillParts() assistant.SkillParts
}

// Chat reads the channels a template names, as the caller (getChannel):
// their names, and whether removing may take a part that is not found for
// one that is gone.
type Chat interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	// MembersAmong are those of ids in the channel, for a caller who reads
	// it (Channel): it checks none.
	MembersAmong(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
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

// NewChannels are chat's operations a channel part runs (createChannel,
// addChannelMember), their checks before the channel exists, its undoing
// (DiscardChannel) and what removing does to it (updateChannel).
type NewChannels interface {
	CheckNewChannel(ctx context.Context, req channels.NewChannel) (chat.Channel, error)
	CheckNewMembers(ctx context.Context, userIDs, in []uuid.UUID) error
	CreateChannel(ctx context.Context, req channels.NewChannel) (chat.ChannelView, error)
	AddMember(ctx context.Context, channelID, userID uuid.UUID) (chat.Member, error)
	// OpenDirect is the caller's direct conversation with others, which an
	// assistant part names for the applier's own workflow (openDirect).
	OpenDirect(ctx context.Context, others []uuid.UUID) (chat.ChannelView, error)
	// FindDirect is that conversation without opening one.
	FindDirect(ctx context.Context, others []uuid.UUID) (chat.ChannelView, error)
	DiscardChannel(ctx context.Context, channelID uuid.UUID) error
	UpdateChannel(ctx context.Context, id uuid.UUID, change channels.ChannelChange) (chat.ChannelView, error)
}

// Labels are the workspace's labels, which a channel part puts on its
// channel by name (listLabels, addChannelLabel).
type Labels interface {
	Labels(ctx context.Context) ([]labels.Label, error)
	Add(ctx context.Context, channelID, labelID uuid.UUID) error
}

// Invitations invite a channel part's guests (createInvites).
type Invitations interface {
	Invites(ctx context.Context, rows []invitations.InviteRequest) ([]invitations.InviteResult, error)
}

// Workflows are the workflows module's operations a workflow part runs
// (validateWorkflow, createWorkflow, updateWorkflow) and its undoing.
// ValidateInNewChannel is for one in a channel part's channel; MayCreate
// returns the name a workflow gets beside those taken.
type Workflows interface {
	ValidateInNewChannel(ctx context.Context, r workflows.Request) (workflows.Validation, error)
	Validate(ctx context.Context, r workflows.Request) (workflows.Validation, error)
	MayCreate(ctx context.Context, r workflows.Request, taken ...string) (string, error)
	Create(ctx context.Context, r workflows.Request) (workflows.Workflow, error)
	Get(ctx context.Context, id uuid.UUID) (workflows.Workflow, error)
	// Exists tells one the caller may not see from one that is gone.
	Exists(ctx context.Context, id uuid.UUID) (bool, error)
	Update(ctx context.Context, id uuid.UUID, ch workflows.Change) (workflows.Workflow, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

// Store keeps the applied templates; internal/postgres implements it. A
// lookup that finds nothing returns templates.ErrNotFound.
type Store interface {
	// Insert stores a and writes ev in its transaction.
	Insert(ctx context.Context, a Applied, ev templates.AppliedEvent) error
	// AddInvitations keeps the ids of the invitations issued, by the
	// channel they are for, at the part that created it, beside those it
	// has (WithInvitations), and writes ev in its transaction; an applied template not there is templates.ErrNotFound.
	AddInvitations(ctx context.Context, id uuid.UUID, issued map[uuid.UUID][]uuid.UUID, ev templates.AppliedEvent) error
	// Replace stores next in the place of was, which an update read, and
	// writes ev in its transaction. templates.ErrStale is one that changed
	// since (Unchanged), templates.ErrNotFound one no longer there.
	Replace(ctx context.Context, was, next Applied, ev templates.AppliedEvent) error
	// Claim notes at as when an update or a removal claimed was, as read;
	// templates.ErrStale and templates.ErrNotFound as for Replace.
	Claim(ctx context.Context, was Applied, at time.Time) error
	// Release ends the claim of at and keeps what undoing made of the
	// parts restored (WithRestored); nothing once that claim is over.
	Release(ctx context.Context, id uuid.UUID, at time.Time, restored []AppliedPart) error
	// Delete deletes the applied template id while claimed is its claim and
	// writes ev in its transaction. templates.ErrStale is one another has
	// claimed since, templates.ErrNotFound one not there.
	Delete(ctx context.Context, id uuid.UUID, claimed time.Time, ev templates.AppliedEvent) error
	Applied(ctx context.Context, id uuid.UUID) (Applied, error)
	// Visible lists, newest first, up to limit applied templates with an
	// id below before (zero: from the newest) that viewer owns or applied
	// and, with admin, those without owner.
	Visible(ctx context.Context, viewer uuid.UUID, admin bool, before uuid.UUID, limit int) ([]Applied, error)
	// OwnedBy lists those a person owns, oldest first.
	OwnedBy(ctx context.Context, person uuid.UUID) ([]Applied, error)
	// ErasePerson deletes those a person owns, takes them off those they
	// applied and their id out of every other's values (WithoutPerson).
	ErasePerson(ctx context.Context, person uuid.UUID) error
}

// Audit records what applying did, by identifiers.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Ports are what applying needs.
type Ports struct {
	Templates   Templates
	Assistants  Assistants
	Chat        Chat
	Channels    Channels
	NewChannels NewChannels
	Labels      Labels
	Invitations Invitations
	Workflows   Workflows
	DataSets    DataSets
	Documents   Documents
	Store       Store
	Audit       Audit
	Logger      *slog.Logger
	Now         func() time.Time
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
	// Channel is a channel part's.
	Channel *ChannelPreview
	// Assistant is an assistant part's.
	Assistant *AssistantPreview
	// ChannelID is the channel of a membership, a workflow, a data set or a
	// document; zero for one applying creates, the channel part
	// *ChannelPart, and for the applier's own workflow, which has none.
	ChannelID   uuid.UUID
	ChannelPart *int
	// AlreadyMember is a membership the assistant has already.
	AlreadyMember bool
	DataSet       *DataSetPreview
	Workflow      *WorkflowPreview
	Skill         *SkillPreview
	Document      *DocumentPreview
	// Refusal is why the part's operation would refuse the caller.
	Refusal *Refusal
}

// ChannelPreview is the channel applying creates, owned by the caller.
type ChannelPreview struct {
	Name   string
	Kind   chat.Kind
	Topic  string
	Labels []string
	// Members are the accounts applying adds.
	Members []uuid.UUID
	// Guests are the addresses to invite as guests of this channel once it
	// exists: with Invites the caller may (InviteGuests), else an admin.
	Guests  []string
	Invites bool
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
	// Name is the one it gets, with a number where the applier has one of
	// their own by the template's name already.
	Name  string
	Scope workflows.Scope
	// Enabled is false for one that fills a data set: a person enables it
	// once they checked what it writes and who reads that.
	Enabled    bool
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
	// RefusedEncrypted is any of them in an end-to-end encrypted channel,
	// where the server reads nothing.
	RefusedEncrypted RefusalCode = "encrypted"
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
	// Claimed is when the update or removal that runs now claimed it; zero
	// for none.
	Claimed time.Time
	// Uninvited are the guests' addresses by their channel part's index,
	// for an admin to invite: only in Apply's answer, never stored.
	Uninvited map[int][]string
}

// event is a's change for the screens that list it.
func (a Applied) event() templates.AppliedEvent {
	return templates.AppliedEvent{AppliedID: a.ID, OwnerID: a.OwnerID, AppliedBy: a.AppliedBy}
}

// AppliedPart is what one part created or used.
type AppliedPart struct {
	Index int    `json:"index"`
	Kind  string `json:"kind"`
	// ID is the channel, the assistant, a membership's channel, the data
	// set, the workflow, the skill or the document.
	ID uuid.UUID `json:"id"`
	// ChannelID is the channel the part is in, zero for an assistant, a
	// skill, a channel and the applier's own workflow, and for a workflow
	// applied before it was kept.
	ChannelID uuid.UUID `json:"channelId,omitzero"`
	// Created is false for an existing assistant, for a membership the
	// assistant had already and for the channel's own document: removing
	// the applied template leaves them.
	Created bool `json:"created"`
	// Approved is a skill applying approved.
	Approved bool `json:"approved,omitempty"`
	// Joined is when the membership applying created began: taking it
	// back names it, so a later membership of the same assistant stays.
	Joined *time.Time `json:"joined,omitempty"`
	// Written is a new document's UpdatedAt once it had its text: removing
	// leaves one that someone changed since.
	Written *time.Time `json:"written,omitempty"`
	// Invitations are the ids of the guest invitations issued for a channel
	// part (InviteGuests).
	Invitations []uuid.UUID `json:"invitations,omitempty"`
	// Hash is the hash of the part's content as written (Content), which
	// updating compares with what is there.
	Hash string `json:"hash"`
	// Key is what the part is known by in every version of its template
	// (definition.KeyOf); empty for one that has none, and for one applied
	// before it was kept.
	Key string `json:"key,omitempty"`
	// Direct is an assistant's direct conversation with who applied it,
	// where the template names it.
	Direct uuid.UUID `json:"direct,omitzero"`
	// Obsolete is a part the version applied no longer has, whose removal
	// has not succeeded yet.
	Obsolete bool `json:"obsolete,omitempty"`
}
