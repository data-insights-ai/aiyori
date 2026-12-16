// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Page is one page of a list and the cursor of the next one, which is the
// zero UUID after the last page.
type Page[T any] struct {
	Items []T
	Next  uuid.UUID
	// Prev leads to newer items, where a list pages both ways
	// ([Service.MessagesAround]); zero at the newest and elsewhere.
	Prev uuid.UUID
}

// Service is what the chat module does. Every method acts for the caller
// in the context (identity.PrincipalFrom).
type Service struct {
	store    Store
	accounts Accounts
	blobs    BlobStore
	now      func() time.Time
	// logger reports what fails after a commit (WithLogger).
	logger *slog.Logger
	// The collaborators, by purpose; each works without its module.
	records   recordPorts
	presence  presencePorts
	workspace workspacePorts
	// previews queues and shows link previews (SetPreviews); a no-op without them.
	previews Previews
	// authors says whose links get no previews (WithAuthors); nil: nobody's.
	authors Authors
	// invocations admits agents that are no member and logs every call
	// (SetInvocations); without it no agent that is no member answers.
	invocations Invocations
}

// recordPorts are what chat keeps for compliance: the audit log
// (WithAudit), the legal holds in force (SetHolds; none without them),
// whether encrypted channels are forbidden (SetEncryptionPolicy) and the
// MLS delivery service (SetEpochs), without which no channel is
// encrypted.
type recordPorts struct {
	audit  Audit
	holds  Holds
	policy EncryptionPolicy
	epochs Epochs
}

// presencePorts are who a broadcast reaches: who is online for <@here>
// (SetPresence; unknown without it) and who ignores mentions of a whole
// channel (SetBroadcastIgnorers; nobody without it).
type presencePorts struct {
	online   Presence
	ignorers BroadcastIgnorers
}

// workspacePorts are the workspace's rules chat enforces (WithWorkspace;
// a new workspace's without them) and who is in a group (SetGroups).
type workspacePorts struct {
	rules  Workspace
	groups Groups
}

// Option changes how a Service is built; tests use them.
type Option func(*Service)

// WithClock makes the service read the time from now.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// WithLogger logs what fails once a change is committed, such as
// a step after a commit; without it nothing is logged.
func WithLogger(l *slog.Logger) Option { return func(s *Service) { s.logger = l } }

// NewService builds the service; blobs keeps the bytes of attachments.
func NewService(store Store, accounts Accounts, blobs BlobStore, opts ...Option) *Service {
	s := &Service{
		store: store, accounts: accounts, blobs: blobs, now: time.Now, logger: slog.New(slog.DiscardHandler),
		records:     recordPorts{audit: noAudit{}, holds: noHolds{}, policy: noPolicy{}, epochs: noEpochs{}},
		presence:    presencePorts{online: noPresence{}, ignorers: noIgnorers{}},
		workspace:   workspacePorts{rules: noRules{}, groups: noGroups{}},
		previews:    noPreviews{},
		invocations: NoInvocations{},
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Access is what the caller may do in one channel.
type Access struct {
	Caller  identity.Principal
	Channel Channel
	Member  *Member
	// Invocations are the caller's open invocations here when it is an
	// agent that is no member (ADR 0040): it reads only within their
	// grants (Reads) and writes only their replies (Writes), and only
	// while they are open. Never an open answer alone (AnswersIn of the
	// previous release): only the invocation and its grant are proof.
	Invocations []Invocation
	// maxFiles is how many files a message may have; Post and Edit set it
	// from the workspace's rules before attaching.
	maxFiles int
}

// Admin tells whether the caller acts as an admin in this channel.
func (a Access) Admin() bool { return a.Caller.ActsAsAdminIn(a.Channel.ID) }

// Owner tells whether the caller owns the channel.
func (a Access) Owner() bool { return a.Member != nil && a.Member.Role == RoleOwner }

// Joined tells whether the caller is a member of the channel.
func (a Access) Joined() bool { return a.Member != nil }

// CanRead: members read the whole channel, and everyone signed in but a
// guest reads public channels (ADR 0019). An agent that is no member
// reads only what its invocations' grants read, never past the message
// that asked, even with the whole conversation granted; every path it
// takes checks each message (Reads, Within), so CanRead is false for it.
func (a Access) CanRead() bool {
	return a.readsAll()
}

// readsAll is whether the caller reads every message of the channel: as
// a member, or as a public channel's reader.
func (a Access) readsAll() bool {
	return a.Joined() || a.Channel.Kind == KindPublic && !a.Caller.Guest()
}

// Reads reports whether the caller reads m: everything a member or a
// public channel's reader reads, an agent that is no member only what one
// of its invocations' grants reads (Invocation.Reads).
func (a Access) Reads(m Message) bool {
	return a.readsAll() || slices.ContainsFunc(a.Invocations, func(i Invocation) bool { return i.Reads(m) })
}

// Writes reports whether the caller may write the reply: a member may
// write any of its own, an agent that is no member only an open
// invocation's reply.
func (a Access) Writes(replyID uuid.UUID) bool {
	return a.Joined() || slices.ContainsFunc(a.Invocations, func(i Invocation) bool { return i.ReplyID == replyID })
}

// Bounds is what the caller reads for a store's query to filter by: nil
// for one who reads the whole channel, else its invocations' grants.
func (a Access) Bounds() *ReadBounds {
	if a.readsAll() {
		return nil
	}
	b := bounds(a.Invocations)
	return &b
}

// Within keeps of messages those the caller reads (Reads).
func (a Access) Within(messages []Message) []Message {
	if a.readsAll() {
		return messages
	}
	return slices.DeleteFunc(slices.Clone(messages), func(m Message) bool { return !a.Reads(m) })
}

// Manage: owners and admins change a channel; nobody changes a direct one.
func (a Access) Manage() error {
	if a.Channel.Kind == KindDirect || !a.Owner() && !a.Admin() {
		return ErrForbidden
	}
	return nil
}

// accessTo loads a channel for the caller; a channel the caller may not
// read is ErrNotFound, so its id reveals nothing. Channel names are one
// namespace, so a taken name does show that some channel has it
// (README.md). Every operation on a channel, its members, messages,
// threads and files passes here, so a key limited to channels (ADR 0009)
// is held to them by this one check; listings pass the same limit to the
// store (Principal.Channels).
func (s *Service) accessTo(ctx context.Context, channelID uuid.UUID) (Access, error) {
	a, err := s.access(ctx, channelID)
	if err == nil && !a.CanRead() {
		return Access{}, ErrNotFound
	}
	return a, err
}

// access is accessTo for a caller that may read only some messages by an
// invocation's grant: it is ErrNotFound only where the caller reads no
// message, and Access.Reads decides each. Only the reads of messages and
// the writing of a reply take it (Service.message, the lists of
// history).
func (s *Service) access(ctx context.Context, channelID uuid.UUID) (Access, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Access{}, err
	}
	if !p.Reaches(channelID) {
		return Access{}, ErrNotFound
	}
	c, err := s.store.ChannelByID(ctx, channelID)
	if err != nil {
		return Access{}, err
	}
	a := Access{Caller: p, Channel: c}
	m, err := s.store.Member(ctx, channelID, p.UserID)
	switch {
	case err == nil:
		a.Member = &m
	case !errors.Is(err, ErrNotFound):
		return Access{}, err
	default:
		if a.Invocations, err = s.invocations.Open(ctx, p.UserID, channelID); err != nil {
			return Access{}, fmt.Errorf("read invocations: %w", err)
		}
	}
	if !a.readsAll() && len(a.Invocations) == 0 {
		return Access{}, ErrNotFound
	}
	return a, nil
}

// MemberHolder is what StillMember reads in a write's transaction; every
// Store is one.
type MemberHolder interface {
	ChannelForKeyShare(ctx context.Context, id uuid.UUID) (Channel, error)
	Member(ctx context.Context, channelID, userID uuid.UUID) (Member, error)
}

// StillMember checks again, in a write's transaction tx, that the caller
// of a is a member of its channel: membership is read before the
// transaction (accessTo), and a removal could commit in between. It holds
// the channel against ChannelForUpdate, which every removal takes, so no
// removal commits until the write does, and one that committed before is
// seen. A caller removed meanwhile gets what accessTo would give them
// now: ErrForbidden where they still read the channel, else ErrNotFound.
// A write that locks the channel FOR UPDATE itself calls StillMemberIn
// instead: a KEY SHARE before it would deadlock two such writes.
func StillMember(ctx context.Context, tx MemberHolder, a Access) error {
	c, err := tx.ChannelForKeyShare(ctx, a.Channel.ID)
	if err != nil {
		return err
	}
	return StillMemberIn(ctx, tx, a, c)
}

// StillMemberIn is StillMember in channel c, which the write's transaction
// tx already holds (ChannelForUpdate or ChannelForKeyShare).
func StillMemberIn(ctx context.Context, tx MemberHolder, a Access, c Channel) error {
	_, err := tx.Member(ctx, c.ID, a.Caller.UserID)
	if !errors.Is(err, ErrNotFound) {
		return err
	}
	if (Access{Caller: a.Caller, Channel: c}).CanRead() {
		return ErrForbidden
	}
	return ErrNotFound
}

// active asks identity, through may, whether the caller may bring every
// id in: an unknown or disabled account, or someone else's assistant or
// service account, is the caller's mistake, anything else a failure.
func (s *Service) active(ctx context.Context, ids []uuid.UUID, may func(context.Context, []uuid.UUID) error) error {
	err := may(ctx, ids)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, identity.ErrNotFound), errors.Is(err, ErrNotFound):
		return fmt.Errorf("%w: userIds: unknown or disabled account", ErrInvalidInput)
	default:
		return fmt.Errorf("check accounts: %w", err)
	}
}

// Readable reports whether the account may follow a conversation's
// realtime channel: nil when it may read the conversation. Admin rights
// play no part, as for reading; a guest reads no public channel it is not
// in, so its role is the account's.
func (s *Service) Readable(ctx context.Context, userID, channelID uuid.UUID) error {
	role, err := s.roleOf(ctx, userID)
	if err != nil {
		return err
	}
	ctx = identity.WithPrincipal(ctx, identity.Principal{UserID: userID, Role: role})
	_, err = s.accessTo(ctx, channelID)
	return err
}

// Invitable is Readable for a channel a guest may be invited to (ADR
// 0019): never a direct conversation, which answers ErrNotFound like one
// the account does not read. It checks no caller.
func (s *Service) Invitable(ctx context.Context, userID, channelID uuid.UUID) error {
	role, err := s.roleOf(ctx, userID)
	if err != nil {
		return err
	}
	ctx = identity.WithPrincipal(ctx, identity.Principal{UserID: userID, Role: role})
	a, err := s.accessTo(ctx, channelID)
	switch {
	case err != nil:
		return err
	case a.Channel.Kind == KindDirect:
		return ErrNotFound
	case a.Channel.Encrypted:
		// Only a member brings someone into an encrypted channel, from
		// their browser (ADR 0006); an invitation would not.
		return fmt.Errorf("%w: an encrypted channel: a member adds the guest once it joined", ErrForbidden)
	}
	return nil
}

// CoMembers lists the accounts in a channel with userID, for identity,
// which shows a guest only those (ADR 0019). It checks no caller.
func (s *Service) CoMembers(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	return s.store.CoMembers(ctx, userID)
}

// roleOf is RoleGuest for a guest and RoleMember for everyone else: what
// an account reads, without the admin rights reading never uses.
func (s *Service) roleOf(ctx context.Context, userID uuid.UUID) (identity.Role, error) {
	guests, err := s.accounts.Guests(ctx, []uuid.UUID{userID})
	if err != nil {
		return "", fmt.Errorf("check guests: %w", err)
	}
	if len(guests) > 0 {
		return identity.RoleGuest, nil
	}
	return identity.RoleMember, nil
}

// WithWorkspace makes the service enforce the rules of w. Without it the
// service follows the rules of a new workspace (noRules).
func WithWorkspace(w Workspace) Option { return func(s *Service) { s.workspace.rules = w } }

// noRules are the rules of a new workspace: everyone creates channels, no
// edit or delete window, the server's upload bounds and the default limit
// of 20 members for notifying a whole channel.
type noRules struct{}

func (noRules) Workspace(context.Context) (identity.Workspace, error) {
	return identity.Workspace{
		TimeZone: "UTC", ChannelCreation: identity.WhoEveryone, Invitations: identity.WhoAdmins, EmojiCreation: identity.WhoEveryone, NotifyAllMembers: 20,
		MaxUploadSize: MaxAttachmentSize, MaxAttachments: MaxAttachments, LinkPreviews: true,
	}, nil
}

// rules reads the workspace's rules, never above the server's bounds.
func (s *Service) rules(ctx context.Context) (identity.Workspace, error) {
	w, err := s.workspace.rules.Workspace(ctx)
	if err != nil {
		return identity.Workspace{}, fmt.Errorf("read the workspace rules: %w", err)
	}
	w.MaxUploadSize = min(w.MaxUploadSize, MaxAttachmentSize)
	w.MaxAttachments = min(w.MaxAttachments, MaxAttachments)
	return w, nil
}

// inWindow refuses an author's edit or delete once the workspace's window
// for it has passed; 0 minutes is no window.
func (s *Service) inWindow(what string, minutes int, m Message) error {
	if minutes > 0 && s.now().Sub(m.CreatedAt) > time.Duration(minutes)*time.Minute {
		return fmt.Errorf("%w: messages can be %s for %d minutes after posting", ErrExpired, what, minutes)
	}
	return nil
}

// editable is the caller's own message and its channel, if the caller may
// still change it. Like posting, editing needs membership: an author who
// left a public channel reads it still, but no longer writes in it.
func (s *Service) editable(ctx context.Context, messageID uuid.UUID) (Message, Access, error) {
	return s.editableAs(ctx, messageID, Writable)
}

// editableAs is editable with writable deciding whether the channel takes
// the change: text (Writable) or ciphertext (CiphertextWritable).
func (s *Service) editableAs(ctx context.Context, messageID uuid.UUID, writable func(Channel) error) (Message, Access, error) {
	m, a, err := s.message(ctx, messageID)
	if err != nil {
		return Message{}, Access{}, err
	}
	if !a.Joined() || m.AuthorID != a.Caller.UserID || m.Deleted() {
		return Message{}, Access{}, ErrForbidden
	}
	if err := writable(a.Channel); err != nil {
		return Message{}, Access{}, err
	}
	// The workspace's edit window, and its files per message for what the
	// edit attaches.
	rules, err := s.rules(ctx)
	if err != nil {
		return Message{}, Access{}, err
	}
	if err := s.inWindow("edited", rules.EditWindowMinutes, m); err != nil {
		return Message{}, Access{}, err
	}
	a.maxFiles = rules.MaxAttachments
	return m, a, nil
}
