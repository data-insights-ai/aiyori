// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package chat owns conversations: public and private channels, direct
// conversations, their members and messages. A message's metadata and its
// text are kept apart, and every reader of the text goes through
// [Service.Bodies], so channels can later be end-to-end encrypted
// (docs/adr/0006-end-to-end-encryption.md).
package chat

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Kind is what a conversation is.
type Kind string

// The kinds. A public channel is open to everyone signed in; a private one
// to its members; a direct conversation has 2 to 8 fixed members and no name.
const (
	KindPublic  Kind = "public"
	KindPrivate Kind = "private"
	KindDirect  Kind = "direct"
)

// Role is what a member may do in a channel.
type Role string

// The roles. Owners rename, archive and remove members; the creator is one.
const (
	RoleOwner  Role = "owner"
	RoleMember Role = "member"
)

// Channel is a conversation.
type Channel struct {
	ID    uuid.UUID
	Kind  Kind
	Name  string // empty for direct conversations
	Topic string
	// Description says what the channel is for, longer than its topic.
	Description string
	// Default: every new member of the workspace joins it (public only).
	Default bool
	// AssistantMode is what assistants do here; ObserverID is the assistant
	// that reads every new message in observe mode, zero otherwise.
	AssistantMode AssistantMode
	ObserverID    uuid.UUID
	// ObservePause is when the observer reads again and why it paused
	// (PauseObserving); zero when it never paused.
	ObservePause ObservePause
	// ObservePauseLiftedAt is when a pause for billing was last lifted
	// (LiftBillingPauses, or an admin setting the assistant); a refusal
	// from before it pauses no more.
	ObservePauseLiftedAt time.Time
	// Posting is who writes messages here (posting.go).
	Posting Posting
	// LinkPreviews: the links posted here get previews, as far as the
	// workspace and their author allow; off, new links get none.
	LinkPreviews bool
	// Autonomy is the channel's own autonomy, empty while it follows the
	// workspace's (Service.Autonomy).
	Autonomy   identity.Autonomy
	DirectKey  string
	Encrypted  bool
	CreatedBy  uuid.UUID
	CreatedAt  time.Time
	ArchivedAt *time.Time
}

// Archived reports whether the channel takes no new messages.
func (c Channel) Archived() bool { return c.ArchivedAt != nil }

// Member is a person or service account in a channel.
type Member struct {
	ChannelID uuid.UUID
	UserID    uuid.UUID
	Role      Role
	JoinedAt  time.Time
	// AddedBy is who added the member (AddMember, AddNewMember); zero for
	// one who joined, created the channel or came through a group or a
	// share.
	AddedBy uuid.UUID
	// LastReadID is the newest message the member has read in the
	// channel; zero when none.
	LastReadID uuid.UUID
	// Looked says the member is no new one: they marked something read here
	// since they joined, where they start with everything before as read,
	// or joined before channels showed new members their document first.
	Looked bool
	// HiddenAt is when the member closed the conversation in their
	// sidebar (hideConversation); nil when shown.
	HiddenAt *time.Time
}

// ChannelView is a channel as one person sees it: with their role, empty
// when they are not a member.
type ChannelView struct {
	Channel
	Role Role
	// LastReadID is the member's read position; zero when none.
	LastReadID uuid.UUID
	// FirstLook says the caller is a new member who has not looked here
	// yet (Member.Looked); only of one conversation.
	FirstLook bool
	// Head is the conversation's positions and the member's read position
	// (ADR 0032); only in the member's own list.
	Head Head
	// Unread says messages from others came after the member's read
	// position; only in the member's own list.
	Unread bool
	// UnreadCount counts them, up to [MaxUnread], in a direct conversation
	// alone: a channel tells whether, which costs one message at most.
	UnreadCount int
	// LastActivityAt is when the newest message shown in it was posted,
	// its creation before the first; only in the member's own list.
	LastActivityAt time.Time
	// Mentions counts the messages and replies after the read position
	// that mention the member, up to [MaxUnread]; only in their own list.
	Mentions int
	// Broadcasts counts the others among them that mention the whole
	// channel (<@channel>, <@here>), up to [MaxUnread]; only in their own
	// list. A message that mentions the member too counts in Mentions.
	Broadcasts int
	// HiddenAt is when the member closed the conversation in their
	// sidebar; only in their own list (Hidden).
	HiddenAt *time.Time
	// Deactivated: a direct conversation whose every other member is
	// disabled or erased, which takes nothing new (ErrDeactivated); in
	// the member's own list and from Service.Channel.
	Deactivated bool
	// NotifyAll: the caller may mention the whole channel (<@channel>,
	// <@here>); only from Service.Channel.
	NotifyAll bool
	// MayPost: the caller may post messages here under its posting mode;
	// only from Service.Channel.
	MayPost bool
}

// MaxUnread is where unread counts stop: "100 or more" says enough.
const MaxUnread = 100

var channelName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,79}$`)

// ChannelNamed reports whether name is a channel's name as stored.
func ChannelNamed(name string) bool { return channelName.MatchString(name) }

// NormalizeChannelName is raw as a channel's name: lower case, without a
// leading #; ErrInvalidInput when it is none.
func NormalizeChannelName(raw string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "#")))
	if !channelName.MatchString(name) {
		return "", fmt.Errorf("%w: name: 1 to 80 of a-z, 0-9, - and _, starting with a letter or digit", ErrInvalidInput)
	}
	return name, nil
}

// MaxDescription bounds a channel's description, in characters.
const MaxDescription = 1000

// NormalizeDescription is raw trimmed, within MaxDescription.
func NormalizeDescription(raw string) (string, error) {
	d := strings.TrimSpace(raw)
	if utf8.RuneCountInString(d) > MaxDescription {
		return "", fmt.Errorf("%w: description: at most %d characters", ErrInvalidInput, MaxDescription)
	}
	return d, nil
}

// NormalizeTopic is raw trimmed, within 250 characters.
func NormalizeTopic(raw string) (string, error) {
	topic := strings.TrimSpace(raw)
	if utf8.RuneCountInString(topic) > 250 {
		return "", fmt.Errorf("%w: topic: at most 250 characters", ErrInvalidInput)
	}
	return topic, nil
}

// DirectMembers returns the members of a direct conversation, which its
// key lists; nil for channels.
func (c Channel) DirectMembers() []uuid.UUID {
	if c.DirectKey == "" {
		return nil
	}
	parts := strings.Split(c.DirectKey, ",")
	ids := make([]uuid.UUID, 0, len(parts))
	for _, p := range parts {
		if id, err := uuid.Parse(p); err == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

// Invisible is a control or format character (category Cf): bidi
// overrides and isolates, zero-width spaces. Beside a name they can turn
// what follows around or hide it, as in a file name (attachment.go).
func Invisible(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }

// DirectKey is the key of the direct conversation of people: their ids,
// sorted and once each.
func DirectKey(people []uuid.UUID) ([]uuid.UUID, string) {
	people = slices.Clone(people)
	slices.SortFunc(people, uuid.UUID.Compare)
	people = slices.Compact(people)
	ids := make([]string, len(people))
	for i, id := range people {
		ids[i] = id.String()
	}
	return people, strings.Join(ids, ",")
}

// NewDirect is a new direct conversation of the people of key, opened by
// by at at: its assistants answer when mentioned and everyone posts.
func NewDirect(key string, by uuid.UUID, at time.Time) Channel {
	return Channel{
		ID: uuid.NewV7(), Kind: KindDirect, DirectKey: key, CreatedBy: by, CreatedAt: at,
		AssistantMode: AssistantMention, Posting: DefaultPosting(), LinkPreviews: true,
	}
}

// Channel returns one channel the caller may read, or where it answers
// as an agent that is no member by an invocation whose grant reads a
// message at least (ADR 0040): what it is and who is in it.
func (s *Service) Channel(ctx context.Context, id uuid.UUID) (ChannelView, error) {
	a, err := s.introduced(ctx, id)
	if err != nil {
		return ChannelView{}, err
	}
	v := []ChannelView{a.View()}
	if v[0].NotifyAll, err = s.mayNotifyAll(ctx, a); err != nil {
		return ChannelView{}, err
	}
	if v[0].MayPost, err = s.mayPost(ctx, a); err != nil {
		return ChannelView{}, err
	}
	return v[0], s.markDeactivated(ctx, a.Caller.UserID, v)
}

// Autonomy is the autonomy in effect in a channel the caller may read:
// its own, or the workspace's default, and propose wherever the
// workspace holds every channel to it (identity.Workspace.AutonomyOf).
// The modules whose automation writes there read it (docs/explanation/documents-and-polls.md).
func (s *Service) Autonomy(ctx context.Context, channelID uuid.UUID) (identity.Autonomy, error) {
	a, err := s.introduced(ctx, channelID)
	if err != nil {
		return "", err
	}
	w, err := s.rules(ctx)
	if err != nil {
		return "", err
	}
	return w.AutonomyOf(a.Channel.Autonomy), nil
}

// View is the channel as the caller sees it, with their role and read
// position.
func (a Access) View() ChannelView {
	v := ChannelView{Channel: a.Channel}
	if a.Member != nil {
		v.Role = a.Member.Role
		v.LastReadID, v.FirstLook = a.Member.LastReadID, !a.Member.Looked
	}
	return v
}

// Members lists the members of a channel the caller may read, or where
// it answers as an agent that is no member (Channel).
func (s *Service) Members(ctx context.Context, channelID uuid.UUID) ([]Member, error) {
	if _, err := s.introduced(ctx, channelID); err != nil {
		return nil, err
	}
	return s.store.MembersOfChannel(ctx, channelID)
}

// Hidden reports whether the member closed the conversation and nothing
// was posted in it since, so their sidebar leaves it out.
func (v ChannelView) Hidden() bool {
	return v.HiddenAt != nil && !v.LastActivityAt.After(*v.HiddenAt)
}

// Head is the positions of one of a person's conversations (ADR 0032):
// its own, of what can be unread, of the newest mention of the whole
// channel and of the newest change of its name, settings or members, and
// the position the person has read to. Something may be unread when
// LastMsgSeq is past ReadSeq.
type Head struct {
	ChannelID        uuid.UUID
	Seq              int64
	LastMsgSeq       int64
	LastBroadcastSeq int64
	LastMetaSeq      int64
	ReadSeq          int64
}

// ThreadHead is the position of a thread a person follows (ADR 0032): the
// conversation's position that its newest news took, a reply or an
// answer in it that closed.
type ThreadHead struct {
	ChannelID uuid.UUID
	RootID    uuid.UUID
	Seq       int64
}

// introduced is the caller's access to a channel whose ids and members it
// may know: one it reads, or where one of its invocations reads a message
// at least; an ids grant knows no more than the ids it was sent.
func (s *Service) introduced(ctx context.Context, id uuid.UUID) (Access, error) {
	a, err := s.access(ctx, id)
	if err != nil {
		return Access{}, err
	}
	if !a.readsAll() && !slices.ContainsFunc(a.Invocations, func(i Invocation) bool { return i.Grant.Reach != ReachIDs }) {
		return Access{}, ErrNotFound
	}
	return a, nil
}

// DocumentsChannel is Channel for whoever lists its documents: who reads
// the conversation, never an agent there by an invocation alone.
func (s *Service) DocumentsChannel(ctx context.Context, id uuid.UUID) (ChannelView, error) {
	a, err := s.accessTo(ctx, id)
	if err != nil {
		return ChannelView{}, err
	}
	return a.View(), nil
}

// DocumentChannel is the conversation of the document whose message this
// is, for whoever reads the document (Access.ReadsDocument).
func (s *Service) DocumentChannel(ctx context.Context, messageID uuid.UUID) (ChannelView, error) {
	m, a, err := s.readMessage(ctx, messageID)
	if err != nil {
		return ChannelView{}, err
	}
	if !a.ReadsDocument(m) {
		return ChannelView{}, ErrNotFound
	}
	return a.View(), nil
}
