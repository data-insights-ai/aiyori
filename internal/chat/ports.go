// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"errors"
	"io"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Store keeps conversations; internal/chat/postgres implements it.
type Store interface {
	// InTx runs fn with a Store whose writes commit together or not at all.
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	// Emit writes realtime events, in their order; only inside InTx, so
	// they commit with the change they report. Many members of one channel
	// that left follow each other for it to write them together.
	Emit(ctx context.Context, events ...Event) error
	// Notify writes what notify is asked for into the outbox; only inside
	// InTx, so notifications go out exactly when the change commits.
	Notify(ctx context.Context, messages ...notify.Message) error

	ReactionStore
	AcknowledgementStore
	HoldStore
	// FollowThread makes userID follow the thread of rootID. A non-zero
	// readID moves their read position forward to it; zero keeps it, so a
	// new follower has read none of it. One who unfollowed it follows it
	// again only with refollow.
	FollowThread(ctx context.Context, rootID, userID, readID uuid.UUID, refollow bool) error
	// FollowMentioned makes userID follow the thread of rootID, also after
	// they unfollowed it, keeping their read position: a mention's follow.
	FollowMentioned(ctx context.Context, rootID, userID uuid.UUID) error
	// FollowsAmong says, of those of rootIDs whose thread userID follows or
	// unfollowed, whether they follow it.
	FollowsAmong(ctx context.Context, userID uuid.UUID, rootIDs []uuid.UUID) (map[uuid.UUID]bool, error)
	InteractionStore
	PollStore
	SealedPollStore

	ChannelByID(ctx context.Context, id uuid.UUID) (Channel, error)
	// ChannelForUpdate reads a channel and locks it until the end of the
	// transaction, so membership changes of one channel run one at a time.
	ChannelForUpdate(ctx context.Context, id uuid.UUID) (Channel, error)
	// ChannelForKeyShare reads a channel and holds it until the end of the
	// transaction against ChannelForUpdate, so a write that read the
	// caller's membership after it sees every removal that committed
	// before and no removal commits during it (StillMember).
	ChannelForKeyShare(ctx context.Context, id uuid.UUID) (Channel, error)
	// UpdateChannel stores every field but the id, the direct key, the
	// encryption and the creation; ErrConflict when the name is taken.
	UpdateChannel(ctx context.Context, c Channel) error
	// ChannelPosters is the channel's poster list, in the order named.
	ChannelPosters(ctx context.Context, channelID uuid.UUID) ([]Poster, error)

	Member(ctx context.Context, channelID, userID uuid.UUID) (Member, error)
	// HideConversation closes the conversation in the member's sidebar
	// at at; ShowConversation shows it again, false when it was shown.
	HideConversation(ctx context.Context, channelID, userID uuid.UUID, at time.Time) error
	ShowConversation(ctx context.Context, channelID, userID uuid.UUID) (bool, error)
	MembersOfChannel(ctx context.Context, channelID uuid.UUID) ([]Member, error)
	// MembersAmong returns those of userIDs who are members of the channel,
	// without reading its other members.
	MembersAmong(ctx context.Context, channelID uuid.UUID, userIDs []uuid.UUID) ([]uuid.UUID, error)
	// OwnersOfChannel lists the channel's owners, oldest member first.
	OwnersOfChannel(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error)
	// ReadStates reports for those of userIDs with a read position where
	// the message is (the thread of threadRootID when it is not zero, else
	// the conversation) whether they read it: the position is at or past
	// it and, for an assistant's answer, they last marked it read after
	// it closed. The one rule of what is read; the unread counts hold it too.
	ReadStates(ctx context.Context, channelID, threadRootID, messageID uuid.UUID, userIDs []uuid.UUID) (map[uuid.UUID]bool, error)
	// CoMembers lists everyone in a conversation with userID, the account
	// itself among them while it is in one (presence uses it too).
	CoMembers(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
	// CountMembers is how many members the channel has.
	CountMembers(ctx context.Context, channelID uuid.UUID) (int, error)
	// CountMembersUpTo is how many members the channel has, counted no
	// further than most.
	CountMembersUpTo(ctx context.Context, channelID uuid.UUID, most int) (int, error)

	// LockMember locks a member's row to the end of the transaction, for a
	// write that moves the member's read position after it has taken the
	// conversation's position (ADR 0032): member before head, the order a
	// removal and an erasure take them in, so the two never wait for each
	// other. No member is no error.
	LockMember(ctx context.Context, channelID, userID uuid.UUID) error
	InsertMessage(ctx context.Context, m Message) error
	// MessageForUpdate reads a message and locks it until the end of the
	// transaction, so two edits get different version numbers.
	MessageForUpdate(ctx context.Context, id uuid.UUID) (Message, error)
	MessageByID(ctx context.Context, id uuid.UUID) (Message, error)
	// MessagesByID reads those of ids that exist, in no particular order.
	MessagesByID(ctx context.Context, ids []uuid.UUID) ([]Message, error)
	// MessagesOfChannel lists messages older than the cursor id, newest
	// first; within keeps only those it reads (Access.Bounds), nil every
	// one, so a page is full while more follow.
	MessagesOfChannel(ctx context.Context, channelID, before uuid.UUID, limit int, within *ReadBounds) ([]Message, error)
	// RepliesOf lists a thread's replies older than the cursor id, newest
	// first, within as above.
	RepliesOf(ctx context.Context, rootID, before uuid.UUID, limit int, within *ReadBounds) ([]Message, error)
	// Threads sums up the replies of those of the ids that have any.
	Threads(ctx context.Context, rootIDs []uuid.UUID) (map[uuid.UUID]Thread, error)
	// ThreadParticipants lists who wrote a thread's first message or a
	// reply in it and is still a member of its channel.
	ThreadParticipants(ctx context.Context, rootID uuid.UUID) ([]uuid.UUID, error)
	MarkEdited(ctx context.Context, id uuid.UUID, at time.Time) error
	MarkDeleted(ctx context.Context, id uuid.UUID, at time.Time) error
	InsertVersion(ctx context.Context, v Version) error
	// LatestVersions returns the current text of those of ids that are
	// messages of the channel and have one.
	LatestVersions(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]Version, error)
	VersionsOfMessage(ctx context.Context, id uuid.UUID) ([]Version, error)
	DeleteVersions(ctx context.Context, id uuid.UUID) error

	// InsertMentions records that m mentions each of userIDs; recorded ones stay.
	InsertMentions(ctx context.Context, m Message, userIDs []uuid.UUID) error
	// MentionsOfMessage lists who a message mentions.
	MentionsOfMessage(ctx context.Context, messageID uuid.UUID) ([]uuid.UUID, error)
	// DeleteMentions removes the message's mentions of userIDs.
	DeleteMentions(ctx context.Context, messageID uuid.UUID, userIDs []uuid.UUID) error
	// SetBroadcast records the message's broadcast; the empty one removes it.
	SetBroadcast(ctx context.Context, m Message, b Broadcast) error
	// BroadcastOf is the message's broadcast, empty for none.
	BroadcastOf(ctx context.Context, messageID uuid.UUID) (Broadcast, error)

	// EnqueueAnswer enqueues the job that writes an answer; only inside
	// InTx, so it runs only for a message that was saved.
	EnqueueAnswer(ctx context.Context, j AnswerJob) error
	// EnqueueObserve enqueues the job of a channel's observer to read a new
	// message; only inside InTx, like EnqueueAnswer.
	EnqueueObserve(ctx context.Context, j ObserveJob) error

	// AttachmentForUpdate reads an attachment and locks it until the end of
	// the transaction, so it is attached once and not purged meanwhile.
	AttachmentForUpdate(ctx context.Context, id uuid.UUID) (Attachment, error)
	// AttachToMessage sets the message; ErrNotFound unless it is unattached
	// and not deleted.
	AttachToMessage(ctx context.Context, id, messageID uuid.UUID) error
	// AttachmentsOfMessages returns the files of those of ids that are
	// messages of the channel, oldest upload first, without deleted ones.
	AttachmentsOfMessages(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID][]Attachment, error)
	MarkAttachmentDeleted(ctx context.Context, id uuid.UUID, at time.Time) error
	MarkMessageAttachmentsDeleted(ctx context.Context, messageID uuid.UUID, at time.Time) error

	// SetOriginChangedAt records when a relayed message last changed on the
	// other side; in the transaction of its
	// edit (chat's Edit, which a relayed edit runs through).
	SetOriginChangedAt(ctx context.Context, messageID uuid.UUID, at time.Time) error
	// SetNoPreviews records whether a message's links get no previews
	// (Message.NoPreviews); in the transaction of its edit.
	SetNoPreviews(ctx context.Context, messageID uuid.UUID, off bool) error

	// DeletePin takes the pin away; false when there was none. Delete
	// unpins in its transaction.
	DeletePin(ctx context.Context, messageID uuid.UUID) (bool, error)
	// SavedAmong returns which of messageIDs the user saved.
	SavedAmong(ctx context.Context, userID uuid.UUID, messageIDs []uuid.UUID) ([]uuid.UUID, error)

	// EmbeddingsOf says which of ids have a vector (internal/chat/search
	// keeps them).
	EmbeddingsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]EmbeddingInfo, error)
}

// EmbeddingInfo says that a message has a vector, of which model and
// since when, as its author's export shows it.
type EmbeddingInfo struct {
	Model      string
	EmbeddedAt time.Time
}

// BlobStore keeps the bytes of attachments. rho-kit's storage backends
// satisfy it (disk or S3, wrapped in its encryption; internal/app).
type BlobStore interface {
	Put(ctx context.Context, key string, r io.Reader, meta storage.ObjectMeta) error
	// Get returns an error wrapping storage.ErrObjectNotFound for a missing key.
	Get(ctx context.Context, key string) (io.ReadCloser, storage.ObjectMeta, error)
	// Delete succeeds for a missing key.
	Delete(ctx context.Context, key string) error
}

// Accounts tells chat which accounts exist, what they are and whether the
// caller may bring them into a conversation; the identity module answers it (wired in internal/app).
type Accounts interface {
	// Addable returns ErrNotFound unless the caller may bring every id into
	// a channel: an enabled account, an assistant of a person only for its
	// owner or an admin, a service account of a person only for its owner.
	Addable(ctx context.Context, ids []uuid.UUID) error
	// Directable is Addable for a direct conversation: a person's service
	// account for anyone too.
	Directable(ctx context.Context, ids []uuid.UUID) error
	// ServiceAccountsOf returns the ids of each person's own service
	// accounts, which leave a channel with them.
	ServiceAccountsOf(ctx context.Context, ownerIDs []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error)
	// ServiceAccountOwner is the owner of a person's service account, the
	// zero UUID for any other account; it joins only where its owner is.
	ServiceAccountOwner(ctx context.Context, id uuid.UUID) (uuid.UUID, error)
	// Kinds returns the kind of every id that is an account.
	Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
	// Parties returns what each of ids that is a service account is to the
	// API (ADR 0040): an agent, a workflow's or a system account; one left
	// out is an agent.
	Parties(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Party, error)
	// ActiveOf returns those of ids that are enabled accounts, in their order
	// and without repeats, in one lookup.
	ActiveOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	// Manages returns those of ids that are assistants the caller manages
	// (owns, or any as an admin), disabled ones too.
	Manages(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	// Guests returns those of ids that are guests (docs/explanation/guests.md), disabled ones
	// too: they read no public channel, nor does an audience with one.
	Guests(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Workspace tells chat the workspace's rules it enforces: who creates
// channels, who notifies a whole channel, the edit and delete windows,
// upload limits, the time zone of the statistics. The identity service answers it (wired in internal/app,
// WithWorkspace).
type Workspace interface {
	Workspace(ctx context.Context) (identity.Workspace, error)
}

// Audit records what chat does for the audit log (CMP-1): channels
// created and changed, membership, deleted messages and files. The audit
// module answers it.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Groups is chat's port to the groups module (docs/explanation/user-groups.md,
// docs/adr/0018-feature-modules.md): who is in a group, an entry for each
// group that exists with its enabled people in the order they were added,
// and the groups' names. internal/app sets it (SetGroups); without the
// module chat knows no group, so a group's mention reaches nobody.
//
// For linked groups (docs/explanation/user-groups.md), LockGroups calls fn with the groups of
// ids that exist, as they are while they are locked shared: a change of
// them (their members, who manages them) waits until fn returns, as it
// waits for the module's own following, and a check of the links made
// under a manager's right waits too. fn calls no other method of the port
// but FollowLater, which in the caller's transaction has the module call
// grouplinks' Follow for each of people once it committed: durably, at
// least once, each in a transaction of its own.
type Groups interface {
	GroupMembers(ctx context.Context, groupIDs []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error)
	GroupNames(ctx context.Context, groupIDs []uuid.UUID) (map[uuid.UUID]string, error)
	LockGroups(ctx context.Context, groupIDs []uuid.UUID, fn func(ctx context.Context, locked map[uuid.UUID]LockedGroup) error) error
	FollowLater(ctx context.Context, groupID uuid.UUID, people []uuid.UUID) error
}

// LockedGroup is a group as LockGroups read it: its name, its enabled
// people in the order they were added, and the account that changes it
// by hand (its enabled creator, while no provider manages it, over SCIM
// or a claim), zero for none.
type LockedGroup struct {
	Name    string
	People  []uuid.UUID
	Manager uuid.UUID
}

// noGroups knows no group, the default without the groups module.
type noGroups struct{}

func (noGroups) GroupMembers(context.Context, []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error) {
	return map[uuid.UUID][]uuid.UUID{}, nil
}

func (noGroups) GroupNames(context.Context, []uuid.UUID) (map[uuid.UUID]string, error) {
	return map[uuid.UUID]string{}, nil
}

func (noGroups) LockGroups(ctx context.Context, _ []uuid.UUID, fn func(context.Context, map[uuid.UUID]LockedGroup) error) error {
	return fn(ctx, map[uuid.UUID]LockedGroup{})
}

// FollowLater fails: without the module nobody would follow later.
func (noGroups) FollowLater(context.Context, uuid.UUID, []uuid.UUID) error {
	return errors.New("chat: no groups module follows a group later")
}

// SetGroups lets messages mention groups and channels add them; every
// role sets it before it serves (Check).
func (s *Service) SetGroups(g Groups) { s.workspace.groups = g }

// GroupNames names the groups of those ids that exist, for a mention shown
// outside the app (a shared channel's other side). It checks no caller.
func (s *Service) GroupNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return s.workspace.groups.GroupNames(ctx, ids)
}

// LinkPreview is what the page a message links to says of itself: its
// title, description and site name, fetched by the server, never an
// image (docs/explanation/shared-channels.md).
type LinkPreview struct {
	Position    int
	URL         string
	Title       string
	Description string
	SiteName    string
}

// Previews is the port chat calls to show link previews with its
// messages; the previews module implements it
// (docs/adr/0018-feature-modules.md, "The slots").
// The module hears of new texts from the outbox, not from chat. It is
// optional: without the module, or in a role that shows none, chat uses
// a no-op.
type Previews interface {
	// Of returns the ready previews of those of ids that have any, by
	// position.
	Of(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]LinkPreview, error)
}

// noPreviews is Previews without the module: none are shown.
type noPreviews struct{}

func (noPreviews) Of(context.Context, []uuid.UUID) (map[uuid.UUID][]LinkPreview, error) {
	return nil, nil
}

// SetPreviews makes the service show p's previews. internal/app calls it
// from its table of core ports, before the role serves.
func (s *Service) SetPreviews(p Previews) { s.previews = p }

// Check reports a port the service needs that is unset; every role calls
// it before it serves. Previews, Attached and Groups are optional and default to
// no-ops, so only a nil one set by mistake fails.
func (s *Service) Check() error {
	var errs []error
	if s.previews == nil {
		errs = append(errs, errors.New("chat: the Previews port is nil"))
	}
	if s.attached == nil {
		errs = append(errs, errors.New("chat: the Attached port is nil"))
	}
	if s.workspace.groups == nil {
		errs = append(errs, errors.New("chat: the Groups port is nil"))
	}
	if s.records.policy == nil || s.records.epochs == nil {
		errs = append(errs, errors.New("chat: an encryption port is nil"))
	}
	return errors.Join(append(errs, s.checkHolds())...)
}

// Moderable returns a message whose parts, such as a link preview, the
// caller may take off: their own, or any as the channel's owner or an
// admin; ErrForbidden for others and for a deleted message. Modules that
// change what a message shows ask it (previews).
func (s *Service) Moderable(ctx context.Context, messageID uuid.UUID) (Message, error) {
	m, a, err := s.message(ctx, messageID)
	if err != nil {
		return Message{}, err
	}
	if m.Deleted() || m.AuthorID != a.Caller.UserID && !a.Owner() && !a.Admin() {
		return Message{}, ErrForbidden
	}
	return m, nil
}

// BroadcastIgnorers is who chose to ignore mentions of a whole channel
// (<@channel>, <@here>, <@all>) in it: notify's ignoreBroadcasts, as in
// Mattermost. Chat tells them of none: <@here> mentions none of them and
// their channel list counts no broadcast there.
type BroadcastIgnorers interface {
	// IgnoringBroadcasts keeps those of userIDs who ignore them in the
	// channel.
	IgnoringBroadcasts(ctx context.Context, channelID uuid.UUID, userIDs []uuid.UUID) ([]uuid.UUID, error)
	// BroadcastsIgnoredBy are the channels in which userID ignores them.
	BroadcastsIgnoredBy(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
}

// SetBroadcastIgnorers sets who ignores mentions of a whole channel;
// without it nobody does.
func (s *Service) SetBroadcastIgnorers(b BroadcastIgnorers) { s.presence.ignorers = b }

// BroadcastIgnorers is who ignores mentions of a whole channel, as notify
// tells chat.
func (k Kernel) BroadcastIgnorers() BroadcastIgnorers { return k.s.presence.ignorers }

// noIgnorers knows nobody who ignores broadcasts.
type noIgnorers struct{}

func (noIgnorers) IgnoringBroadcasts(context.Context, uuid.UUID, []uuid.UUID) ([]uuid.UUID, error) {
	return nil, nil
}

func (noIgnorers) BroadcastsIgnoredBy(context.Context, uuid.UUID) ([]uuid.UUID, error) {
	return nil, nil
}
