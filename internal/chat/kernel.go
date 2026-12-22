// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Kernel is what chat's parts in sub-packages (internal/chat/<part>) build
// on: the one store with its transactions, so their steps share chat's,
// and the checks every part of the service shares. Only those parts use
// it (internal/checks); everyone else calls the services.
type Kernel struct{ s *Service }

// Kernel returns the service's shared parts.
func (s *Service) Kernel() Kernel { return Kernel{s} }

// Store is the service's one store.
func (k Kernel) Store() Store { return k.s.store }

// Now is the service's clock.
func (k Kernel) Now() time.Time { return k.s.now() }

// Logger reports what fails after a commit.
func (k Kernel) Logger() *slog.Logger { return k.s.logger }

// Blobs keeps the files' bytes.
func (k Kernel) Blobs() BlobStore { return k.s.blobs }

// Accounts is identity, as chat asks it.
func (k Kernel) Accounts() Accounts { return k.s.accounts }

// InTx runs fn in a transaction and writes the events it adds in the same
// transaction.
func (k Kernel) InTx(ctx context.Context, fn func(ctx context.Context, tx Store, ev *Events) error) error {
	return k.s.inTx(ctx, fn)
}

// InTxAs is k's InTx with the store as a part's own port S, which the
// store implements beside Store; a store that does not is an error.
func InTxAs[S any](ctx context.Context, k Kernel, fn func(ctx context.Context, tx S, ev *Events) error) error {
	return k.InTx(ctx, func(ctx context.Context, tx Store, ev *Events) error {
		own, ok := tx.(S)
		if !ok {
			return fmt.Errorf("chat: the store %T does not implement %v", tx, reflect.TypeFor[S]())
		}
		return fn(ctx, own, ev)
	})
}

// AccessTo loads a channel for the caller; one the caller may not read is
// ErrNotFound.
func (k Kernel) AccessTo(ctx context.Context, channelID uuid.UUID) (Access, error) {
	return k.s.accessTo(ctx, channelID)
}

// Message loads a message and the caller's access to its channel.
func (k Kernel) Message(ctx context.Context, id uuid.UUID) (Message, Access, error) {
	return k.s.message(ctx, id)
}

// ReadMessage is Message for a caller that reads it by any grant of its
// invocations: the reads of a message or a thread, and the writing of a
// reply.
func (k Kernel) ReadMessage(ctx context.Context, id uuid.UUID) (Message, Access, error) {
	return k.s.readMessage(ctx, id)
}

// ReadAccess is AccessTo for the lists of messages, which keep only what
// the caller reads (Access.Within): an agent that is no member reads its
// grant there.
func (k Kernel) ReadAccess(ctx context.Context, channelID uuid.UUID) (Access, error) {
	return k.s.access(ctx, channelID)
}

// Editable is the caller's own message and its access, if the caller may
// still change it.
func (k Kernel) Editable(ctx context.Context, messageID uuid.UUID) (Message, Access, error) {
	return k.s.editable(ctx, messageID)
}

// Rules are the workspace's rules chat enforces.
func (k Kernel) Rules(ctx context.Context) (identity.Workspace, error) { return k.s.rules(ctx) }

// Record notes a change of p after it committed. Details name ids and
// fields, never text.
func (k Kernel) Record(ctx context.Context, p identity.Principal, action audit.Action, target string, details map[string]string) {
	k.s.record(ctx, p, action, target, details)
}

// GroupMembers is the members of each of the groups ids, from the
// groups module (none without it).
func (k Kernel) GroupMembers(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error) {
	return k.s.workspace.groups.GroupMembers(ctx, ids)
}

// GroupNames names the groups of ids that exist, through the Groups port.
func (k Kernel) GroupNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return k.s.workspace.groups.GroupNames(ctx, ids)
}

// LockGroups calls fn with the groups while they are locked, through the
// Groups port.
func (k Kernel) LockGroups(ctx context.Context, groupIDs []uuid.UUID, fn func(context.Context, map[uuid.UUID]LockedGroup) error) error {
	return k.s.workspace.groups.LockGroups(ctx, groupIDs, fn)
}

// FollowLater has the groups module follow each of people after the
// transaction, through the Groups port.
func (k Kernel) FollowLater(ctx context.Context, groupID uuid.UUID, people []uuid.UUID) error {
	return k.s.workspace.groups.FollowLater(ctx, groupID, people)
}

// Active asks identity whether the caller may bring every id into a
// channel.
func (k Kernel) Active(ctx context.Context, ids []uuid.UUID) error {
	return k.s.active(ctx, ids, k.s.accounts.Addable)
}

// Directable asks identity whether the caller may open a direct
// conversation with every id: as Active, and anyone's service account.
func (k Kernel) Directable(ctx context.Context, ids []uuid.UUID) error {
	return k.s.active(ctx, ids, k.s.accounts.Directable)
}

// Page is a page of messages of c as the caller sees them.
func (k Kernel) Page(ctx context.Context, c Channel, messages []Message, limit int) (Page[MessageView], error) {
	return k.s.page(ctx, c, messages, limit)
}

// WithText is messages of c as views with their text, nothing more.
func (k Kernel) WithText(ctx context.Context, c Channel, messages []Message) ([]MessageView, error) {
	return k.s.bodies(ctx, c, messages)
}

// View is the message id as the caller sees it (Service.Message).
func (k Kernel) View(ctx context.Context, id uuid.UUID) (MessageView, error) {
	return k.s.Message(ctx, id)
}

// MayWrite is nil when the caller, the author of replyID, may still
// write there: an active member of a channel the server may write to.
func (k Kernel) MayWrite(ctx context.Context, replyID uuid.UUID) error {
	return k.s.mayWrite(ctx, replyID)
}

// WithFileLimit sets on a how many files a message may have.
func (k Kernel) WithFileLimit(ctx context.Context, a Access) (Access, error) {
	return k.s.withFileLimit(ctx, a)
}

// WithAudit records channel, membership and deletion changes in a.
func WithAudit(a Audit) Option { return func(s *Service) { s.records.audit = a } }

// noAudit records nothing, for a service built without WithAudit.
type noAudit struct{}

func (noAudit) Record(context.Context, audit.Entry) {}

// record notes a change of p after it committed. Details name ids and
// fields, never text.
func (s *Service) record(ctx context.Context, p identity.Principal, action audit.Action, target string, details map[string]string) {
	s.records.audit.Record(ctx, audit.Entry{Action: action, Target: target, Actor: p.UserID, KeyID: p.KeyID, Details: details})
}

// ChannelTarget is a channel as an audit target.
func ChannelTarget(id uuid.UUID) string { return "channels/" + id.String() }

// MemberTarget is a channel's member as an audit target.
func MemberTarget(channelID, userID uuid.UUID) string {
	return ChannelTarget(channelID) + "/members/" + userID.String()
}

// AuthorKind is what the account id is, for a message's echo.
func (k Kernel) AuthorKind(ctx context.Context, id uuid.UUID) (identity.Kind, error) {
	return k.s.authorKind(ctx, id)
}

// Author is what the account id is as an author, kind and party, for a
// message's echo.
func (k Kernel) Author(ctx context.Context, id uuid.UUID) (identity.Kind, identity.Party, error) {
	v, err := k.s.author(ctx, id)
	return v.AuthorKind, v.AuthorParty, err
}

// InWindow refuses an author's change of m (what: "edited", "deleted")
// once the workspace's window of minutes for it has passed.
func (k Kernel) InWindow(what string, minutes int, m Message) error {
	return k.s.inWindow(what, minutes, m)
}

// MayNotifyAll reports whether the caller may mention the whole channel
// of a (<@channel>, <@here>).
func (k Kernel) MayNotifyAll(ctx context.Context, a Access) (bool, error) {
	return k.s.mayNotifyAll(ctx, a)
}

// Presence is who is online, as the presence part tells chat.
func (k Kernel) Presence() Presence { return k.s.presence.online }

// WithSaved marks the views the caller saved.
func (k Kernel) WithSaved(ctx context.Context, views []MessageView) error {
	return k.s.withSaved(ctx, views)
}

// MaxFiles is how many files one message of the channel holds (WithFileLimit).
func (a Access) MaxFiles() int { return a.maxFiles }

// Show shows the conversation in userID's sidebar again, telling their
// devices when they had closed it (sidebar.Service.Hide); the sidebar and
// opening a direct conversation call it.
func (k Kernel) Show(ctx context.Context, channelID, userID uuid.UUID) error {
	return k.InTx(ctx, func(ctx context.Context, tx Store, events *Events) error {
		shown, err := tx.ShowConversation(ctx, channelID, userID)
		if shown {
			events.ToMembers([]Member{{ChannelID: channelID, UserID: userID}})
		}
		return err
	})
}

// PreviewsOff is Service.PreviewsOff, for the messages part's posts and
// edits.
func (k Kernel) PreviewsOff(ctx context.Context, c Channel, authorID uuid.UUID) (bool, error) {
	return k.s.PreviewsOff(ctx, c, authorID)
}

// withAuthors adds what each author is. An id identity does not know, a
// deleted account's, shows as a person, the plain mark.
func (s *Service) withAuthors(ctx context.Context, views []MessageView) error {
	ids := make([]uuid.UUID, 0, len(views))
	for _, v := range views {
		ids = append(ids, v.AuthorID)
	}
	slices.SortFunc(ids, uuid.UUID.Compare)
	kinds, err := s.accounts.Kinds(ctx, slices.Compact(ids))
	if err != nil {
		return fmt.Errorf("look up authors: %w", err)
	}
	var services []uuid.UUID
	for id, kind := range kinds {
		if kind == identity.KindService {
			services = append(services, id)
		}
	}
	parties := map[uuid.UUID]identity.Party{}
	if len(services) > 0 {
		if parties, err = s.accounts.Parties(ctx, services); err != nil {
			return fmt.Errorf("look up authors: %w", err)
		}
	}
	for i := range views {
		views[i].AuthorKind = cmp.Or(kinds[views[i].AuthorID], identity.KindPerson)
		views[i].AuthorParty = cmp.Or(parties[views[i].AuthorID], identity.PartyOf(views[i].AuthorKind))
	}
	return nil
}

// authorKind is what the caller is, for the echo of Post and Edit; asked
// before the change, so a failed lookup never answers an error for a
// message that was saved.
func (s *Service) authorKind(ctx context.Context, id uuid.UUID) (identity.Kind, error) {
	v, err := s.author(ctx, id)
	return v.AuthorKind, err
}

// author is a view of nothing but what the account id is as an author
// (AuthorKind, AuthorParty), for the echo of Post and Edit.
func (s *Service) author(ctx context.Context, id uuid.UUID) (MessageView, error) {
	views := []MessageView{{AuthorID: id}}
	if err := s.withAuthors(ctx, views); err != nil {
		return MessageView{}, err
	}
	return views[0], nil
}

// AuthorPartyOrKind is what the API shows the author as: AuthorParty,
// or what AuthorKind tells where it was not looked up.
func (v MessageView) AuthorPartyOrKind() identity.Party {
	return cmp.Or(v.AuthorParty, identity.PartyOf(v.AuthorKind))
}
