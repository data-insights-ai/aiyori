// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// SystemKind is what a system message records (docs/adr/0024-system-messages.md).
type SystemKind string

// The kinds of system messages: changes of a channel's members and of
// its name, topic, description and archive state, and a channel passing
// to a new owner when its only owner's account was deleted.
const (
	SystemJoined      SystemKind = "joined"
	SystemLeft        SystemKind = "left"
	SystemAdded       SystemKind = "added"
	SystemRemoved     SystemKind = "removed"
	SystemRenamed     SystemKind = "renamed"
	SystemTopic       SystemKind = "topic"
	SystemDescription SystemKind = "description"
	SystemArchived    SystemKind = "archived"
	SystemUnarchived  SystemKind = "unarchived"
	// SystemOwner is how the API shows an added record that is a hand-over
	// (System.Owner); the store keeps it as added, which its check on the
	// kinds admits, so no migration and no release before need to know it.
	SystemOwner SystemKind = "owner"
)

// System is a system message's record: who was added, removed or
// made owner (UserID), and the old and new text of a renamed channel or
// a changed topic or description. The message's author is who made the change.
type System struct {
	Kind   SystemKind `json:"kind"`
	UserID uuid.UUID  `json:"userId,omitzero"`
	From   string     `json:"from,omitzero"`
	To     string     `json:"to,omitzero"`
	// Owner marks an added record as UserID taking the channel over from
	// the author, whose account was deleted; UserID may have been a
	// member before.
	Owner bool `json:"owner,omitzero"`
}

// Shown is the kind as the API shows it: owner for a hand-over.
func (s System) Shown() SystemKind {
	if s.Kind == SystemAdded && s.Owner {
		return SystemOwner
	}
	return s.Kind
}

// ErrSystemMessage refuses a reply, a reaction or an edit to a system
// message.
var ErrSystemMessage = fmt.Errorf("%w: a system message takes no replies, reactions or edits", ErrConflict)

// Membership is the system message of userID coming into a channel (in)
// or leaving it, and its author: by themselves, joined or left; by
// someone else, added or removed by them. Without a caller (a group
// that follows a provider) the person comes or goes themselves.
func Membership(ctx context.Context, userID uuid.UUID, in bool) (uuid.UUID, System) {
	p, err := identity.PrincipalFrom(ctx)
	switch self := err != nil || p.UserID == userID || p.UserID == (uuid.UUID{}); {
	case self && in:
		return userID, System{Kind: SystemJoined}
	case self:
		return userID, System{Kind: SystemLeft}
	case in:
		return p.UserID, System{Kind: SystemAdded, UserID: userID}
	default:
		return p.UserID, System{Kind: SystemRemoved, UserID: userID}
	}
}

// PostSystem stores a system message in tx: no text, so search,
// previews and assistants never see it, and no message.posted, so no
// notification, push or webhook follows; the event of the change itself
// tells the channel's readers to refetch.
func PostSystem(ctx context.Context, tx interface {
	InsertMessage(ctx context.Context, m Message) error
}, channelID, author uuid.UUID, at time.Time, s System,
) error {
	return tx.InsertMessage(ctx, Message{ID: uuid.NewV7(), ChannelID: channelID, AuthorID: author, CreatedAt: at, System: &s})
}
