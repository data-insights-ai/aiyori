// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package identity owns who may use Aiyori: people, service accounts
// and assistants, their passkeys, invitations and sessions. Other modules ask
// it for the caller of a request through [PrincipalFrom].
package identity

import (
	"context"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"uuid"
)

// Role is what a person may do in the organization.
type Role string

// The roles. Admins manage people and settings; members use the chat; a
// guest, from outside the organization, reads and writes only in the
// channels it was invited to and sees only the people it shares one with
// (docs/explanation/guests.md); compliance, a member besides, keeps and exports what legal
// holds cover (docs/explanation/legal-holds.md), which no
// admin does by being one.
const (
	RoleAdmin      Role = "admin"
	RoleMember     Role = "member"
	RoleGuest      Role = "guest"
	RoleCompliance Role = "compliance"
)

// Valid reports whether r is one of the roles.
func (r Role) Valid() bool {
	return r == RoleAdmin || r == RoleMember || r == RoleGuest || r == RoleCompliance
}

// NeedsAdminToGrant reports whether only an admin may give the role, by an
// invitation, a role change or any other way an account gets one: every
// role but member, an allowlist, so a new role needs an admin until
// decided otherwise.
func (r Role) NeedsAdminToGrant() bool { return r != RoleMember }

// Kind is what an account is.
type Kind string

// The kinds. A person signs in with passkeys; a service account has no
// address, passkeys or sessions and acts only through API keys; an
// assistant is like a service account, owned by the organization or a
// person, and the assistant module gives it a model and instructions.
const (
	KindPerson    Kind = "person"
	KindService   Kind = "service"
	KindAssistant Kind = "assistant"
)

// User is an account: a person, a service account or an assistant.
type User struct {
	ID   uuid.UUID
	Kind Kind
	// Email is empty for a service account and an assistant.
	Email string
	// EmailConfirmed: the person redeemed an invitation link mailed to
	// Email (email_confirmed_at); false for an address nobody confirmed.
	EmailConfirmed bool
	DisplayName    string
	// Initials are an assistant's avatar; empty for others, whose avatar
	// shows the initials of their name.
	Initials string
	Role     Role
	// Handle is the random WebAuthn user handle the person's passkeys store.
	Handle    []byte
	CreatedAt time.Time
	// CreatedBy is who created a service account or an assistant.
	CreatedBy *uuid.UUID
	// OwnerID is the person an assistant or a personal service account
	// belongs to; nil for the organization's and for every other kind.
	OwnerID  *uuid.UUID
	Disabled bool
	// GuestUntil is when a guest's access ends; the admins' list of
	// accounts sets it (people.Users), nil elsewhere.
	GuestUntil *time.Time
	// ManagedBy names the identity provider that manages the account
	// (provisioning, docs/explanation/provisioning.md), whose name and address only it changes;
	// the admins' list and a profile set it, "" elsewhere and for others.
	ManagedBy string
	// TitleManaged says the provider manages the title too (it maps
	// SCIM's title), which then changes there only; set with ManagedBy.
	TitleManaged bool
	// Provisions is the sign-on provider whose provisioning connection
	// this service account calls for (docs/explanation/provisioning.md), its keys the
	// connection's; the admins' list and externalagents' ServiceAccount
	// set it, nil elsewhere and for others.
	Provisions *ProviderRef
}

// ProviderRef names a sign-on provider.
type ProviderRef struct {
	ID   uuid.UUID
	Name string
}

// Managed is a person an identity provider manages over SCIM: its id for
// them (externalId, also their link's subject), whether it disabled them
// (so it may enable them again) and whether it removed them.
type Managed struct {
	UserID, ProviderID uuid.UUID
	ExternalID         string
	DisabledByProvider bool
	// TitleManaged: the provider sends a title, which it then manages.
	TitleManaged bool
	RemovedAt    *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// ProvisioningAccount is the service account a provider's provisioning
// calls with, bound to that provider, one each, and its state: when the
// provider last called, and when it was last refused and why (a status
// and a detail that names fields only).
type ProvisioningAccount struct {
	AccountID, ProviderID uuid.UUID
	ProviderName          string
	CreatedAt             time.Time
	LastSyncAt            *time.Time
	LastErrorAt           *time.Time
	LastError             string
}

// NormalizeEmail returns the address in the form it is stored and
// compared in, or ErrInvalidInput.
func NormalizeEmail(raw string) (string, error) {
	addr, err := mail.ParseAddress(strings.TrimSpace(raw))
	if err != nil || addr.Name != "" {
		return "", fmt.Errorf("%w: email: not an e-mail address", ErrInvalidInput)
	}
	return strings.ToLower(addr.Address), nil
}

// Profile is what an account tells others about itself, beside its name.
type Profile struct {
	UserID   uuid.UUID
	Title    string
	Pronouns string
	// TimeZone is an IANA name such as "Europe/Vienna", empty when not given.
	TimeZone string
	// TimeZoneHidden shows the time zone to nobody else; the account's own
	// times still follow it.
	TimeZoneHidden bool
	Phone          string
	// EmailVisible shows the account's address to everyone signed in.
	EmailVisible bool
	// Avatar is the version of the avatar shown, zero when there is none.
	// Every change of the picture shown makes a new one, so a URL naming
	// it may be cached for good.
	Avatar uuid.UUID
	// AvatarSource is which avatar is shown: an upload, else the sign-on
	// picture. AvatarPicture is the SHA-256 of the stored sign-on
	// picture's address, nil when none is stored.
	AvatarSource  AvatarSource
	AvatarPicture []byte
	UpdatedAt     time.Time
}

// AvatarSource is where an avatar came from; each is stored apart.
type AvatarSource string

const (
	// AvatarUploaded: the person uploaded it, or an import brought it. It
	// is shown while it is stored.
	AvatarUploaded AvatarSource = "upload"
	// AvatarSignOn: the picture of the person's Google account, taken at
	// sign-on and replaced when Google's changes; shown without an upload.
	AvatarSignOn AvatarSource = "sign_on"
)

// HasAvatar reports whether the account has an avatar image.
func (p Profile) HasAvatar() bool { return p.Avatar != uuid.UUID{} }

// Person is an account with its profile, as others see it: Email is empty
// unless the account shows it, or the caller is the account.
type Person struct {
	User
	Profile
	// Addable is whether the caller may bring the account into a channel
	// (AddableBy): false for another person's assistant, which is shown so
	// its name and profile read in a shared channel, not to be picked, and
	// for another person's service account, which only its owner brings.
	Addable bool
	// Directable is whether the caller may open a direct conversation with
	// the account (DirectableBy): as Addable, and true for any service
	// account, which is there to be written to.
	Directable bool
}

// Preferences are how a person wants the apps to look and behave. They
// live on the server, so every device shows the same choice and an agent
// with an API key can read and change them; never in browser storage.
type Preferences struct {
	// Theme is "auto" (follow the device), "light" or "dark".
	Theme string
	// Density is "comfortable", "compact" or "spacious".
	Density string
	// Language is "auto" (the browser's) or one of "en", "de", "es".
	Language string
	// TimeFormat is "auto" (the language's), "h12" or "h24".
	TimeFormat string
	// SendKey is "enter" or "modEnter" (Ctrl or Cmd with Enter).
	SendKey string
	// LinkPreviews shows link previews under messages; UnreadSection puts
	// unread conversations in a section of their own; JoinLeave shows the
	// system messages of people joining and leaving channels.
	LinkPreviews, UnreadSection, JoinLeave bool
	// PreviewMyLinks lets the links the person posts get previews (the
	// previews module asks it); off, their new links get none.
	PreviewMyLinks bool
}

// DefaultPreferences are what an account has until it changes one.
var DefaultPreferences = Preferences{
	Theme: "auto", Density: "comfortable", Language: "auto", TimeFormat: "auto", SendKey: "enter",
	LinkPreviews: true, JoinLeave: true, PreviewMyLinks: true,
}

// Manager is the identity provider that manages an account, by name, and
// whether it manages the account's title too (Managed.TitleManaged).
type Manager struct {
	Provider string
	Title    bool
}

// Party is what an account is to everyone outside identity (docs/explanation/agents.md,
// "One thing: the agent"): the API's kind. The database keeps Kind
// (assistant and service) so the previous release runs on it; Party is
// derived from the account and what the modules know of it.
type Party string

// The parties.
const (
	PartyPerson Party = "person"
	// PartyAgent: an account someone made to be asked, hosted (an
	// assistant) or external (a person's or the organization's service
	// account).
	PartyAgent Party = "agent"
	// PartyWorkflow: the account a workflow posts as (keyless), and an
	// integration's, which becomes its workflow's (ADR 0037).
	PartyWorkflow Party = "workflow"
	// PartySystem: an account Aiyori runs for a connection of the
	// workspace, a provisioning connection's or a meeting feed's.
	PartySystem Party = "system"
)

// PartyOf is the party of an account of kind as far as the kind alone
// tells: a service account is taken for an agent until its module says
// otherwise (Described).
func PartyOf(kind Kind) Party {
	switch kind {
	case KindAssistant, KindService:
		return PartyAgent
	}
	return PartyPerson
}

// Runtime is where an agent's work runs (docs/explanation/agents.md, "The runtime"),
// chosen when it is made: an assistant is hosted, an agent's service
// account external.
type Runtime string

// The runtimes.
const (
	RuntimeHosted   Runtime = "hosted"
	RuntimeExternal Runtime = "external"
)

// Described is an account as the API shows what it is: its party and,
// for an agent, its runtime; an external agent is Askable where it is no
// member once it has a webhook (sending to Host) and its owner's opt-in
// to the invocation envelope; Askers is then who may ask it there (owner,
// members or everyone, the invocations module's choice), empty otherwise.
type Described struct {
	Party   Party
	Runtime Runtime
	Askable bool
	Askers  string
	Host    string
}

// Agent reports whether d is an agent.
func (d Described) Agent() bool { return d.Party == PartyAgent }

// Runtimes describe service accounts (the invocations module): which are
// agents, workflows' or system accounts, and of an agent whether it can
// be asked where it is no member.
type Runtimes interface {
	DescribeServices(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Described, error)
}
