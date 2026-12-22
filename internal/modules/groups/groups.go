// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package groups is the user groups module (docs/explanation/user-groups.md,
// docs/adr/0018-feature-modules.md): groups such as @backend, which a
// message mentions and a channel adds at once. Chat resolves a group's
// members through its Groups port, which the service implements; chat
// never imports it. The module answers with identity's errors, which the
// core's status mapping knows.
package groups

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ModuleName is the module's name, which the modules that need it name.
const ModuleName = "groups"

// Group is a set of people mentioned and added to channels together, such
// as @backend (docs/explanation/user-groups.md). Members are the enabled people in it, in the
// order they were added; a disabled one is left out until enabled again.
type Group struct {
	ID          uuid.UUID
	Handle      string
	DisplayName string
	CreatedBy   uuid.UUID
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Members     []uuid.UUID
	// ManagedBy is the sign-on provider whose provisioning (SCIM) manages
	// the group, and ExternalID its id for it; only that provisioning
	// changes it. ManagedByName is the provider's name, for the mark.
	ManagedBy     *uuid.UUID
	ExternalID    string
	ManagedByName string
	// ClaimProvider is the sign-on provider whose group claim manages the
	// group, and Claim the value that names it there (docs/explanation/user-groups.md): each
	// sign-in through the provider sets the person's membership, and
	// nothing else changes its members. ManagedByName names it too.
	ClaimProvider *uuid.UUID
	Claim         string
}

// New is what creating a group takes.
type New struct {
	Handle      string
	DisplayName string
	Members     []uuid.UUID
}

// Change renames a group; nil fields stay.
type Change struct {
	Handle, DisplayName *string
}

// MaxMembers is how many people a group holds at most; a mention reaches
// mentions.MaxMentions of them anyway, and adding or linking one to a
// channel adds them a few at a time.
const MaxMembers = 1000

// EventUpdated: a group was created, renamed, deleted or changed its
// members. Everyone hears it on identity.DirectoryTopic and refetches the
// groups; the payload is {"type":"group.updated","groupId":"…"}.
//
// The module hears it too (module.Provides.Emits) and has chat check the
// links made under the group's manager's right (Recheck, docs/explanation/user-groups.md).
const EventUpdated = "group.updated"

// EventMemberAdded and EventMemberRemoved: someone joined or left a
// group, in the change's transaction, on their own topic
// (identity.UserTopic); the payload is
// {"type":"group.member_added","groupId":"…","userId":"…"}. The module
// hears them itself and has the linked channels follow (docs/explanation/user-groups.md):
// durably, at least once, each reading the membership as it is then. A link
// to a large group writes the first kind too, for those it has yet to bring
// in or take out (FollowLater).
const (
	EventMemberAdded   = "group.member_added"
	EventMemberRemoved = "group.member_removed"
)

// handlePattern is the handle as the table checks it: lower case, a letter
// or digit first, at most 40 characters.
var handlePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,39}$`)

// reservedHandles read as mentions of a whole channel.
var reservedHandles = []string{"channel", "here", "everyone"}

// normalizeHandle accepts a handle with or without its @, in any case.
func normalizeHandle(raw string) (string, error) {
	h := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), "@"))
	if !handlePattern.MatchString(h) {
		return "", fmt.Errorf("%w: handle: 1 to 40 of a-z, 0-9, '.', '_' and '-', starting with a letter or digit", identity.ErrInvalidInput)
	}
	if slices.Contains(reservedHandles, h) {
		return "", fmt.Errorf("%w: handle: %q is reserved", identity.ErrInvalidInput, h)
	}
	return h, nil
}

// apply changes g by c and reports whether anything changed.
func (c Change) apply(g *Group) (bool, error) {
	was := *g
	if c.Handle != nil {
		h, err := normalizeHandle(*c.Handle)
		if err != nil {
			return false, err
		}
		g.Handle = h
	}
	if c.DisplayName != nil {
		n, err := identity.NormalizeName("displayName", *c.DisplayName)
		if err != nil {
			return false, err
		}
		g.DisplayName = n
	}
	return g.Handle != was.Handle || g.DisplayName != was.DisplayName, nil
}

// managedBy reports whether p may change the group: its creator, or an
// admin acting across the workspace.
func (g Group) managedBy(p identity.Principal) bool {
	return g.CreatedBy == p.UserID || p.ActsAsAdmin()
}

func target(id uuid.UUID) string { return "groups/" + id.String() }
