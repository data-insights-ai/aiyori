// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

import (
	"context"
	"fmt"
	"time"
	_ "time/tzdata" // time zones are checked by name; the image may have no zoneinfo
)

// Who says who may do something in the workspace.
type Who string

// The choices: every member (admins included), or admins only.
const (
	WhoEveryone Who = "everyone"
	WhoAdmins   Who = "admins"
)

// Valid reports whether w is one of the choices.
func (w Who) Valid() bool { return w == WhoEveryone || w == WhoAdmins }

// Allows reports whether p may do what w guards.
func (w Who) Allows(p Principal) bool { return w == WhoEveryone || p.ActsAsAdmin() }

// MaxPollOptions is the ceiling of a poll's options: the most a form's
// choice offers (chat's catalog).
const MaxPollOptions = 20

// Languages are the languages the web app speaks; a workspace's default is
// one of them.
var Languages = []string{"en", "de", "es"}

// Workspace is the organization's name, logo and rules. The rules are
// enforced where each action happens: identity checks invitations and
// group creation, chat channel creation, the edit and delete windows and uploads.
type Workspace struct {
	Name            string
	DefaultLanguage string
	// TimeZone is an IANA name; the web app shows times in it and the
	// statistics count weeks in it.
	TimeZone        string
	ChannelCreation Who
	// GroupCreation says who creates groups; their creator and admins
	// change them (docs/explanation/user-groups.md).
	GroupCreation Who
	Invitations   Who
	// EmojiCreation says who adds custom emoji; whoever added one and
	// admins delete it.
	EmojiCreation Who
	// ServiceAccountCreation says who creates service accounts: with
	// everyone, each person their own (owned, a member); admins always
	// may, the workspace's too.
	ServiceAccountCreation Who
	// NotifyAllMembers is the largest channel whose members may notify
	// all of it; its owners and admins may in any channel, so 0 leaves it
	// to them.
	NotifyAllMembers int
	// EditWindowMinutes and DeleteWindowMinutes are how long after posting
	// an author may edit or delete a message; 0 means always.
	EditWindowMinutes   int
	DeleteWindowMinutes int
	// MaxUploadSize (bytes) and MaxAttachments (files per message) never
	// exceed the server's Limits; the service fills in the bound where the
	// store holds 0.
	MaxUploadSize  int64
	MaxAttachments int
	// LinkPreviews says whether the server fetches a preview of the links
	// in messages (chat, docs/explanation/shared-channels.md); off, no outside host learns of a link.
	LinkPreviews bool
	// EncryptedChannels lets members create end-to-end encrypted channels
	// (ADR 0006); off by default, so an admin decides. Turning it off
	// keeps the encrypted channels there are.
	EncryptedChannels bool
	// MCPOAuth says whether MCP clients sign in with OAuth (docs/explanation/mcp-oauth.md), and
	// MCPOAuthHosts the hosts of the client ID metadata documents whose
	// clients may connect under MCPOAuthHosts; on by default.
	MCPOAuth      MCPOAuth
	MCPOAuthHosts []string
	// MCPOwnerReading lets a connected tool read with its owner's
	// memberships when its owner asks (docs/explanation/mcp-oauth.md); on by default.
	MCPOwnerReading bool
	// DefaultAutonomy is the autonomy of a channel whose owners chose none
	// (act when empty); AutonomyHeld makes every channel propose, whatever
	// it chose (AutonomyOf).
	DefaultAutonomy Autonomy
	AutonomyHeld    bool
	// PollOptions is the most options a poll offers (chat, docs/explanation/documents-and-polls.md), 2
	// to MaxPollOptions; PollCreation says who posts polls where they
	// post. Chat reads 0 and "" as the defaults, 20 and everyone.
	PollOptions  int
	PollCreation Who
	// LogoUpdatedAt is set when the workspace has a logo.
	LogoUpdatedAt *time.Time
	UpdatedAt     time.Time
}

// Limits are the server's bounds for the upload settings, from its
// configuration; an admin may lower them, never raise them.
type Limits struct {
	MaxUploadSize  int64
	MaxAttachments int
}

// Location is the workspace's time zone, UTC should its name not load.
func (w Workspace) Location() *time.Location {
	loc, err := time.LoadLocation(w.TimeZone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// Within keeps the upload settings inside the bounds; 0 takes the bound.
func (w Workspace) Within(l Limits) Workspace {
	if w.MaxUploadSize <= 0 || w.MaxUploadSize > l.MaxUploadSize {
		w.MaxUploadSize = l.MaxUploadSize
	}
	if w.MaxAttachments <= 0 || w.MaxAttachments > l.MaxAttachments {
		w.MaxAttachments = l.MaxAttachments
	}
	return w
}

// Workspace returns the settings with the upload limits in force. It
// checks no caller: the public part is shown on the sign-in page, and
// other modules read the rules they enforce with it.
func (s *Service) Workspace(ctx context.Context) (Workspace, error) {
	w, err := s.store.Workspace(ctx)
	if err != nil {
		return Workspace{}, fmt.Errorf("read the workspace: %w", err)
	}
	return w.Within(s.settings.Limits), nil
}

// WorkspaceSettings returns every setting and the server's bounds, for
// everyone signed in: the web app follows the rules it shows.
func (s *Service) WorkspaceSettings(ctx context.Context) (Workspace, Limits, error) {
	if _, err := PrincipalFrom(ctx); err != nil {
		return Workspace{}, Limits{}, err
	}
	w, err := s.Workspace(ctx)
	return w, s.settings.Limits, err
}

// MembersAt counts, for each instant, the people with an enabled account
// then. It checks no caller; the statistics that ask check for admins.
func (s *Service) MembersAt(ctx context.Context, at []time.Time) ([]int, error) {
	return s.store.MembersAt(ctx, at)
}

// Autonomy says whether what automation (an assistant, a workflow)
// changes in a channel counts at once or waits for a person
// (docs/explanation/documents-and-polls.md, "Autonomy"). The
// workspace holds the default and may hold every channel to propose; a
// channel's own setting is chat's, a workflow's the workflows module's.
type Autonomy string

// The choices: act and notify (the default), or propose and wait for a
// person.
const (
	AutonomyAct     Autonomy = "act"
	AutonomyPropose Autonomy = "propose"
)

// Valid reports whether a is one of the choices.
func (a Autonomy) Valid() bool { return a == AutonomyAct || a == AutonomyPropose }

// AutonomyOf is the autonomy of a channel whose own setting is own (empty:
// it follows the workspace): propose wherever the workspace holds every
// channel to it, else the channel's own, else the workspace's default.
func (w Workspace) AutonomyOf(own Autonomy) Autonomy {
	switch {
	case w.AutonomyHeld:
		return AutonomyPropose
	case own.Valid():
		return own
	case w.DefaultAutonomy.Valid():
		return w.DefaultAutonomy
	}
	return AutonomyAct
}

// Stricter is propose when either says so: a channel's and a workflow's
// setting together.
func Stricter(a, b Autonomy) Autonomy {
	if a == AutonomyPropose || b == AutonomyPropose {
		return AutonomyPropose
	}
	return AutonomyAct
}
