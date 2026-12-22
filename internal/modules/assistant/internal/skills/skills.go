// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package skills keeps the assistants' skills: folders in the Agent Skills
// format (agentskills.io) bound to the organization, a channel, a person
// or an assistant, validated, pinned by the digest of their files and
// used in a run only once approved (docs/explanation/agent-tools.md).
package skills

import (
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// Scope is whom a skill is bound to.
type Scope string

// The scopes of skills.
const (
	ScopeOrganization Scope = "organization"
	ScopeChannel      Scope = "channel"
	ScopePerson       Scope = "person"
	ScopeAssistant    Scope = "assistant"
)

// Network is what a skill declares its scripts need (docs/explanation/agent-tools.md): offline,
// the default, whose scripts reach nothing, or the internet, whose
// scripts reach public addresses only; each runs on a server of its own.
type Network string

// The declarations of a skill.
const (
	Offline  Network = "offline"
	Internet Network = "internet"
)

// API is what a skill declares its scripts read of Aiyori through the
// API (docs/explanation/agent-tools.md): nothing, the default, or read, the run's channel through
// a key made for the run once the person who asked agreed. Only an
// internet skill may declare it: an offline sandbox reaches nothing.
type API string

// The declarations of what a skill reads through the API.
const (
	APINone API = ""
	APIRead API = "read"
)

// Skill is a stored skill: its scope, what its SKILL.md declares, the
// digest of its files and the digest that was approved, if any.
type Skill struct {
	ID    uuid.UUID
	Scope Scope
	// OwnerID is the channel, person or assistant; zero for the
	// organization.
	OwnerID uuid.UUID
	Manifest
	// Digest pins the files ([Digest]); Size is their bytes together.
	Digest string
	Size   int64
	// ApprovedDigest is the digest someone approved; the skill is used
	// only while it equals Digest. Empty for none.
	ApprovedDigest string
	ApprovedBy     uuid.UUID
	ApprovedAt     *time.Time
	CreatedBy      uuid.UUID
	CreatedAt      time.Time
	UpdatedBy      uuid.UUID
	UpdatedAt      time.Time
	// Source is the connector that imported the skill from its server, nil
	// for an uploaded one.
	Source *Source
}

// Source is where an imported skill comes from: the connector and the URI
// of its SKILL.md at the connector's server (MCP Skills extension).
type Source struct {
	ConnectorID uuid.UUID
	URI         string
}

// Approved reports whether the files are the ones that were approved.
func (s Skill) Approved() bool { return s.ApprovedDigest != "" && s.ApprovedDigest == s.Digest }

// NeedsAdmin reports whether only an admin may approve it: a skill with
// scripts runs code (docs/explanation/agent-tools.md).
func (s Skill) NeedsAdmin() bool { return s.Scripts }

// File is one file of a skill, its path relative to the skill's folder.
type File struct {
	Path    string
	Content []byte
}

// View is a skill as the API shows it: with its files' paths and sizes,
// the body of its SKILL.md, and what the caller may do with it.
type View struct {
	Skill
	Rights
	Files []FileInfo
	Body  string
}

// Rights are what the caller may do with a skill they manage besides
// reading and deleting it.
type Rights struct {
	CanApprove bool
	CanReplace bool
}

// FileInfo is a file's path and size.
type FileInfo struct {
	Path string
	Size int
}

// Reason says why a skill was refused; the web app translates it.
type Reason string

// The reasons a skill is refused.
const (
	ReasonArchive       Reason = "archive"
	ReasonEmpty         Reason = "empty"
	ReasonTooLarge      Reason = "tooLarge"
	ReasonPath          Reason = "path"
	ReasonNoSkillFile   Reason = "noSkillFile"
	ReasonFrontmatter   Reason = "frontmatter"
	ReasonUnknownField  Reason = "unknownField"
	ReasonName          Reason = "name"
	ReasonNameMismatch  Reason = "nameMismatch"
	ReasonDescription   Reason = "description"
	ReasonCompatibility Reason = "compatibility"
	ReasonLicense       Reason = "license"
	ReasonMetadata      Reason = "metadata"
	ReasonAllowedTools  Reason = "allowedTools"
	ReasonNetwork       Reason = "network"
	ReasonResources     Reason = "resources"
	ReasonAPI           Reason = "api"
)

// Invalid refuses a skill that does not follow the format, with the
// reason and the file or field it concerns. It is an
// assistant.ErrInvalidInput.
type Invalid struct {
	Reason Reason
	// Where is the file's path or the field's name; empty when the reason
	// says it all.
	Where string
}

func (e *Invalid) Error() string {
	if e.Where == "" {
		return fmt.Sprintf("skill: %s", e.Reason)
	}
	return fmt.Sprintf("skill: %s: %s", e.Reason, e.Where)
}

// Unwrap makes it an assistant.ErrInvalidInput.
func (e *Invalid) Unwrap() error { return assistant.ErrInvalidInput }

func invalid(r Reason, where string) error { return &Invalid{Reason: r, Where: where} }
