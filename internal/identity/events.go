// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"
	"uuid"
)

// EventType names what changed, in the past tense.
type EventType string

// ProfileUpdated: an account changed its name, profile or avatar. The web
// app refetches the directory and that profile (web/src/realtime/).
const ProfileUpdated EventType = "profile.updated"

// RoleChanged: an admin changed this person's role. Only they hear it, on
// their own topic; the web app refetches who they are, which shows or
// hides the administration.
const RoleChanged EventType = "role.changed"

// PreferencesChanged: a person changed their preferences. Only they hear
// it, on their own topic, so their other open devices refetch them.
const PreferencesChanged EventType = "preferences.changed"

// AccountCreated: a new person's account exists, from a passkey
// registration or single sign-on (insertAccount). It goes to the
// directory, which lists them now, and the api joins them to the default
// channels (internal/realtime/realtime.go).
const AccountCreated EventType = "account.created"

// AccountDisabled: an account was disabled or erased, or went with the
// person who owns it (disable). It goes to the account's own topic, which
// nobody hears any more, and the api ends what the account observed in
// chat, so no channel shows an assistant reading that cannot, and tells
// the partners of its direct conversations (internal/realtime/realtime.go).
const AccountDisabled EventType = "account.disabled"

// AccountEnabled: a disabled account was enabled again (accounts.Enable),
// on its own topic. The api tells chat, whose direct conversations with
// it take messages again (internal/realtime/realtime.go).
const AccountEnabled EventType = "account.enabled"

// SessionEnded: one or more sessions of this account ended by sign-out,
// revocation, a removed sign-on link or provider, or a provider's logout;
// not by expiry or idling, which nothing reports. It goes to the
// account's own topic, and the api hands it to the modules that hear it
// (module.Provides.Hears): the demo erases an ended visit.
const SessionEnded EventType = "session.ended"

// GuestAdmitted: a guest accepted its invitation (docs/explanation/guests.md), on its own
// topic. The api adds it to the invitation's channels
// (internal/realtime/realtime.go), again harmlessly should the relay
// send it twice.
const GuestAdmitted EventType = "guest.admitted"

// PasskeyRemoved says one of a person's passkeys was removed, on their
// own topic, so their open lists of devices refetch.
const PasskeyRemoved EventType = "passkey.removed"

// WorkspaceUpdated: an admin changed the workspace's settings or its logo.
// It goes to the directory, which everyone signed in follows; the web app
// refetches the workspace (its name and logo show on every page).
const WorkspaceUpdated EventType = "workspace.updated"

// APIKeysChanged: a key of this account was issued or revoked. It goes to
// the account's own topic, and for a service account's keys, which admins
// manage, to each admin's too.
const APIKeysChanged EventType = "api_keys.changed"

// SignOnChanged: a sign-on provider was added, changed or removed, the
// sign-on rules changed, or a provider's SCIM connection. It goes
// to each admin's topic (EmitToAdmins); the sign-in page reads its options
// when it is opened.
const SignOnChanged EventType = "sign_on.changed"

// HostsChanged: an admin allowed an internal host or removed one
// (internal/identity/hosts). It goes to each admin's topic (EmitToAdmins),
// whose open lists refetch.
const HostsChanged EventType = "hosts.changed"

// OwnerAccessChanged: a connected tool asked its owner to read with their
// memberships, or such a request was decided or ended (docs/explanation/mcp-oauth.md). It goes
// to the owner's topic; their open lists of waiting requests and grants
// refetch.
const OwnerAccessChanged EventType = "owner_access.changed"

// NoticeCreated: a Notice to a person was written, for the modules alone
// (ServerTopic): the delivery module's worker sends the person's notices.
const NoticeCreated EventType = "account_notice.created"

// InviteMailQueued: a mailed invitation's link is to be sent, for the
// modules alone (ServerTopic): the delivery module's worker sends the
// invitations' mails that are due (invitations.SendMails).
const InviteMailQueued EventType = "invite_mail.queued"

// InvitesChanged: an invitation was issued or accepted, or its mail was
// sent, failed or queued again. It goes to each admin's topic
// (EmitToAdmins), whose open list of pending invitations refetches.
const InvitesChanged EventType = "invites.changed"

// DirectoryTopic is the realtime channel everyone signed in may follow:
// the directory of names and avatars changed.
const DirectoryTopic = "directory"

// ServerTopic is the routing key of an outbox event only modules hear
// (module.Provides.Emits), never a browser: the relay publishes nothing
// on it and no browser may follow it, so a module event whose ids are
// not everyone's business reaches its handlers without a broadcast.
const ServerTopic = "server"

// AdminsTopic is the routing key of an outbox event for every enabled
// admin. No browser follows it: the relay lists the admins after the
// commit and tells each on their own topic, so the writing transaction
// never asks identity for them while it holds a connection of the pool.
const AdminsTopic = "admins"

// UserTopic is the realtime channel of one account. Its name is chat's and
// notify's too (internal/app checks that they agree).
func UserTopic(id uuid.UUID) string { return "user:" + id.String() }

// Event is a change that other browsers should see. It carries identifiers
// only; a client refetches through the API.
type Event struct {
	Type   EventType
	Topic  string
	UserID uuid.UUID
}

// ProfileEvent is ProfileUpdated of an account, for the directory.
func ProfileEvent(userID uuid.UUID) Event {
	return Event{Type: ProfileUpdated, Topic: DirectoryTopic, UserID: userID}
}

// AccountCreatedEvent is AccountCreated of a new person, for the directory.
func AccountCreatedEvent(userID uuid.UUID) Event {
	return Event{Type: AccountCreated, Topic: DirectoryTopic, UserID: userID}
}

// AccountDisabledEvent is AccountDisabled of an account, on its own topic.
func AccountDisabledEvent(userID uuid.UUID) Event {
	return Event{Type: AccountDisabled, Topic: UserTopic(userID), UserID: userID}
}

// AccountEnabledEvent is AccountEnabled of an account, on its own topic.
func AccountEnabledEvent(userID uuid.UUID) Event {
	return Event{Type: AccountEnabled, Topic: UserTopic(userID), UserID: userID}
}

// RoleChangedEvent is RoleChanged of a person, on their own topic.
func RoleChangedEvent(userID uuid.UUID) Event {
	return Event{Type: RoleChanged, Topic: UserTopic(userID), UserID: userID}
}

// PreferencesEvent is PreferencesChanged of an account, for its sessions.
func PreferencesEvent(userID uuid.UUID) Event {
	return Event{Type: PreferencesChanged, Topic: UserTopic(userID), UserID: userID}
}

// GuestAdmittedEvent is GuestAdmitted of a guest, on its own topic.
func GuestAdmittedEvent(userID uuid.UUID) Event {
	return Event{Type: GuestAdmitted, Topic: UserTopic(userID), UserID: userID}
}

// PasskeyRemovedEvent is PasskeyRemoved of a person, on their own topic.
func PasskeyRemovedEvent(userID uuid.UUID) Event {
	return Event{Type: PasskeyRemoved, Topic: UserTopic(userID), UserID: userID}
}

// WorkspaceEvent is WorkspaceUpdated, for the directory.
func WorkspaceEvent() Event {
	return Event{Type: WorkspaceUpdated, Topic: DirectoryTopic}
}

// APIKeysEvent is APIKeysChanged of an account, on its own topic.
func APIKeysEvent(userID uuid.UUID) Event {
	return Event{Type: APIKeysChanged, Topic: UserTopic(userID), UserID: userID}
}

// OwnerAccessEvent is OwnerAccessChanged of an owner, on their own topic.
func OwnerAccessEvent(ownerID uuid.UUID) Event {
	return Event{Type: OwnerAccessChanged, Topic: UserTopic(ownerID), UserID: ownerID}
}

// EmitToAdmins writes an event of type t to each enabled admin's topic, in
// tx: a change that only admins see, such as the sign-on providers.
func EmitToAdmins(ctx context.Context, tx Store, t EventType) error {
	admins, err := tx.EnabledWithRole(ctx, RoleAdmin)
	if err != nil {
		return err
	}
	for _, id := range admins {
		if err := tx.Emit(ctx, Event{Type: t, Topic: UserTopic(id), UserID: id}); err != nil {
			return err
		}
	}
	return nil
}

// RevokeAPIKeys revokes every key of the account in tx that is not revoked
// yet, tells its open pages and returns the keys it revoked, for a caller
// whose audit entry does not already name them; the keys of a service
// account an admin manages tell the admins too, who list them
// (APIKeysChanged).
func RevokeAPIKeys(ctx context.Context, tx Store, userID uuid.UUID, kind Kind, at time.Time) ([]uuid.UUID, error) {
	revoked, err := tx.RevokeAPIKeysOfUser(ctx, userID, at)
	if err != nil {
		return nil, fmt.Errorf("revoke keys: %w", err)
	}
	for _, id := range revoked {
		if err := EndGrant(ctx, tx, id, at); err != nil {
			return nil, err
		}
	}
	if err := tx.Emit(ctx, APIKeysEvent(userID)); err != nil {
		return nil, err
	}
	if kind != KindService {
		return revoked, nil
	}
	return revoked, EmitToAdmins(ctx, tx, APIKeysChanged)
}

// EndGrant ends in tx what goes with a revoked key that is a connected
// tool's grant (docs/explanation/mcp-oauth.md): its tokens, whose refresh family would
// otherwise stay until the grant's original end, and what it may read or
// asks to read for its owner, whose open pages it tells. It does nothing
// for any other key.
func EndGrant(ctx context.Context, tx Store, keyID uuid.UUID, at time.Time) error {
	if err := tx.DeleteOAuthTokensOfKey(ctx, keyID); err != nil {
		return fmt.Errorf("delete the tokens of a revoked grant: %w", err)
	}
	owners, err := tx.EndOwnerAccessOfKey(ctx, keyID, at)
	if err != nil {
		return fmt.Errorf("end the owner access of a revoked grant: %w", err)
	}
	for _, owner := range owners {
		if err := tx.Emit(ctx, OwnerAccessEvent(owner)); err != nil {
			return err
		}
	}
	return nil
}

func sessionEnded(userID uuid.UUID) Event {
	return Event{Type: SessionEnded, Topic: UserTopic(userID), UserID: userID}
}

// EmitSessionsEnded writes SessionEnded for each user, in tx.
func EmitSessionsEnded(ctx context.Context, tx Store, users ...uuid.UUID) error {
	for _, user := range users {
		if err := tx.Emit(ctx, sessionEnded(user)); err != nil {
			return err
		}
	}
	return nil
}

// Payload is the event as the browser receives it:
// {"type":"profile.updated","userId":"…"}; without userId for an event
// of nobody in particular (workspace.updated).
func (e Event) Payload() ([]byte, error) {
	body := map[string]string{"type": string(e.Type)}
	if e.UserID != (uuid.UUID{}) {
		body["userId"] = e.UserID.String()
	}
	return json.Marshal(body, json.Deterministic(true))
}

// Emitted are the outbox events identity writes, each by the kind of
// topic of its one canonical copy (a topic's name up to its colon): a
// module that hears one gets that copy only (module.CoreEvents).
var Emitted = map[EventType]string{
	ProfileUpdated: DirectoryTopic, AccountCreated: DirectoryTopic, WorkspaceUpdated: DirectoryTopic,
	RoleChanged: "user", PreferencesChanged: "user", AccountDisabled: "user", AccountEnabled: "user", APIKeysChanged: "user",
	SessionEnded: "user", PasskeyRemoved: "user", GuestAdmitted: "user", NoticeCreated: ServerTopic, InviteMailQueued: ServerTopic,
}
