// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package proposals keeps what assistants propose of skills: a change to
// a skill their run reads, or a new skill, with a short reason. A
// proposal is never used: the people who may write the skill hear of it
// (notify, skillProposal) and accept it, which writes the skill through
// the skills service as them, or reject it; either deletes it
// (docs/adr/0010-agent-capabilities.md). Its text came from a run that may
// have read text written to steer it, so it is data to review.
package proposals

import (
	"context"
	"log/slog"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// The bounds of proposals: the reason's characters, the proposals that
// wait for one skill or one scope's new skills, and those a list reads.
const (
	MaxReason  = 500
	MaxPending = 10
	maxListed  = 500
)

// Proposal is a change to a skill (SkillID) or a new skill, waiting.
type Proposal struct {
	ID uuid.UUID
	// SkillID is the skill it changes; zero for a new skill.
	SkillID uuid.UUID
	Scope   skills.Scope
	// OwnerID is the channel, person or assistant; zero for the
	// organization.
	OwnerID uuid.UUID
	// Name is the skill's name as the proposed SKILL.md gives it.
	Name string
	// BaseDigest is the digest of the skill's files the change was made
	// on; empty for a new skill.
	BaseDigest string
	Digest     string
	Size       int64
	Reason     string
	// AssistantID proposed it in the run RunID, which answered
	// RequestedBy (zero for nobody).
	AssistantID uuid.UUID
	RequestedBy uuid.UUID
	RunID       uuid.UUID
	// Recipients are the people told of it, whose notifications its end
	// settles.
	Recipients []uuid.UUID
	CreatedAt  time.Time
}

// SourceSkillProposal is the notification of a proposal to whoever may
// write its skill, about it (SubjectProposal), of no conversation and
// from the assistant that proposed it.
const SourceSkillProposal notify.Source = "skillProposal"

// SubjectProposal is the kind of a notification's subject that is a skill
// proposal.
const SubjectProposal = "skillProposal"

// proposedLine is what the push of a proposal says.
var proposedLine = notify.Line{
	"en": "An assistant proposes a skill for you to review",
	"de": "Ein Assistent schlägt Ihnen einen Skill zur Prüfung vor",
	"es": "Un asistente le propone una habilidad para revisar",
}

// RequestID is the id of the notification request that tells person of
// the proposal id, which settles it again (notify.Gone).
func RequestID(id, person uuid.UUID) uuid.UUID {
	return notify.DerivedID(id, string(SourceSkillProposal), person)
}

// Settled are the notify.Gone that settle the notifications of the
// proposal id to recipients.
func Settled(id uuid.UUID, recipients []uuid.UUID) []notify.Message {
	out := make([]notify.Message, len(recipients))
	for i, r := range recipients {
		out[i] = notify.Gone{UserID: r, RequestID: RequestID(id, r)}
	}
	return out
}

// Store keeps the proposals and their files;
// internal/modules/assistant/internal/postgres implements it. A lookup
// that finds nothing is assistant.ErrNotFound.
type Store interface {
	// InsertProposal stores p with its files, and told and ev in its
	// transaction.
	InsertProposal(ctx context.Context, p Proposal, files []skills.File, told []notify.Message, ev assistant.Event) error
	Proposal(ctx context.Context, id uuid.UUID) (Proposal, error)
	// Files are a proposal's files by path.
	Files(ctx context.Context, id uuid.UUID) ([]skills.File, error)
	// ProposalsFor are the waiting proposals person was told of, and for
	// an admin every one but of a person's skill, newest first, at most
	// limit: those they may decide, filtered where they are stored.
	ProposalsFor(ctx context.Context, person uuid.UUID, admin bool, limit int) ([]Proposal, error)
	// Pending counts the proposals for the skill id, or for new skills of
	// scope and owner when id is zero.
	Pending(ctx context.Context, id uuid.UUID, scope skills.Scope, owner uuid.UUID) (int, error)
	// DeleteProposal deletes it with its files, settles its notifications
	// and writes ev, in one transaction; assistant.ErrNotFound when it is
	// gone already.
	DeleteProposal(ctx context.Context, id uuid.UUID, ev assistant.Event) error
	// ProposalsOf are the proposals a person asked the run of, or for
	// their own skills.
	ProposalsOf(ctx context.Context, person uuid.UUID) ([]Proposal, error)
	// DeleteProposalsOf deletes those, settling their notifications.
	DeleteProposalsOf(ctx context.Context, person uuid.UUID) error
}

// Skills reads the stored skills without a caller, for a run's proposal;
// the skills' store answers it.
type Skills interface {
	Skill(ctx context.Context, id uuid.UUID) (skills.Skill, error)
	Files(ctx context.Context, id uuid.UUID) ([]skills.File, error)
	Skills(ctx context.Context, scope skills.Scope, owners []uuid.UUID) ([]skills.Skill, error)
}

// Writer writes skills as the caller, through the path every upload
// takes; *skills.Service answers it.
type Writer interface {
	Writes(ctx context.Context, scope skills.Scope, owner, id uuid.UUID) error
	Contents(ctx context.Context, id uuid.UUID) (skills.Skill, []skills.File, error)
	Create(ctx context.Context, in skills.NewSkill) (skills.View, error)
	Replace(ctx context.Context, id uuid.UUID, files []skills.File) (skills.View, error)
	Approve(ctx context.Context, id uuid.UUID, digest string) (skills.View, error)
	// Writers are who may write a scope's skills, told of a proposal.
	Writers(ctx context.Context, scope skills.Scope, owner uuid.UUID) ([]uuid.UUID, error)
}

// Audit records the decisions; the audit service answers it.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Ports are what a Service works on. The work role, whose runs propose,
// needs Store, Skills and Writer for its Writers; the api, which decides,
// Store, Writer and Audit.
type Ports struct {
	Store  Store
	Skills Skills
	Writer Writer
	Audit  Audit
	Now    func() time.Time
	Logger *slog.Logger
}

// Service proposes, lists and decides proposals.
type Service struct{ Ports }

// NewService returns the service on p; Now is time.Now when nil.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Logger == nil {
		p.Logger = slog.New(slog.DiscardHandler)
	}
	return &Service{p}
}
