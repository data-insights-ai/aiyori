// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Whether the caller may add to a conversation (Postable): not to a direct
// one whose other members are all deactivated, and in a channel only as
// its posting mode lets them (mayAct, the one check of announcement
// channels).

// others are the members of a direct conversation besides userID; none
// for a channel and for the notes to self.
func others(c Channel, userID uuid.UUID) []uuid.UUID {
	if c.Kind != KindDirect {
		return nil
	}
	return slices.DeleteFunc(c.DirectMembers(), func(id uuid.UUID) bool { return id == userID })
}

// MarkDeactivated sets Deactivated on those of views that are direct
// conversations whose every member besides userID is disabled or erased,
// asking identity once. A group conversation with one enabled member
// besides userID stays open, as in Mattermost and Slack.
func (k Kernel) MarkDeactivated(ctx context.Context, userID uuid.UUID, views []ChannelView) error {
	return k.s.markDeactivated(ctx, userID, views)
}

func (s *Service) markDeactivated(ctx context.Context, userID uuid.UUID, views []ChannelView) error {
	var ids []uuid.UUID
	for _, v := range views {
		ids = append(ids, others(v.Channel, userID)...)
	}
	if len(ids) == 0 {
		return nil
	}
	active, err := s.accounts.ActiveOf(ctx, ids)
	if err != nil {
		return fmt.Errorf("look up the members: %w", err)
	}
	for i, v := range views {
		o := others(v.Channel, userID)
		views[i].Deactivated = len(o) > 0 && !slices.ContainsFunc(o, func(id uuid.UUID) bool { return slices.Contains(active, id) })
	}
	return nil
}

// Postable is Writable for adding act to a conversation as the caller of a,
// under its posting mode (mayAct):
// a direct conversation whose every other member is disabled or erased
// stays readable and takes nothing new (ErrDeactivated): no message,
// reply, reaction, answer or file. Deleting what one wrote stays open, as in
// Slack; editing it too, where the posting mode still lets one say it.
func (k Kernel) Postable(ctx context.Context, a Access, act Act) error {
	return k.s.postable(ctx, a, act)
}

func (s *Service) postable(ctx context.Context, a Access, act Act) error {
	if err := Writable(a.Channel); err != nil {
		return err
	}
	v := []ChannelView{{Channel: a.Channel}}
	if err := s.markDeactivated(ctx, a.Caller.UserID, v); err != nil {
		return err
	}
	if v[0].Deactivated {
		return ErrDeactivated
	}
	return s.mayAct(ctx, a, act)
}

// PostingMode says who writes messages in a channel.
type PostingMode string

// The posting modes. In an announcement channel only its owners, admins
// and posters write messages; its other members, the readers, react and
// reply in threads as the channel's Posting allows.
const (
	PostingEveryone     PostingMode = "everyone"
	PostingAnnouncement PostingMode = "announcement"
)

// Posting is a channel's posting mode and what its readers may do in an
// announcement channel.
type Posting struct {
	Mode            PostingMode
	ReaderReactions bool
	ReaderReplies   bool
}

// DefaultPosting is a new channel's: everyone posts, and once it becomes
// an announcement channel its readers react and reply in threads, as a
// question about an announcement belongs under it.
func DefaultPosting() Posting {
	return Posting{Mode: PostingEveryone, ReaderReactions: true, ReaderReplies: true}
}

// Announcement reports whether only posters write messages here.
func (p Posting) Announcement() bool { return p.Mode == PostingAnnouncement }

// PosterKind is what a poster is: an account (a person, an assistant or a
// service account) or a group of the groups module, whose people post.
type PosterKind string

// The kinds of posters.
const (
	PosterAccount PosterKind = "account"
	PosterGroup   PosterKind = "group"
)

// Poster is one entry of a channel's poster list.
type Poster struct {
	Kind PosterKind
	ID   uuid.UUID
}

// MaxPosters bounds a channel's poster list.
const MaxPosters = 100

// Act is what the caller adds to a channel, which its posting mode
// decides (Kernel.Postable).
type Act int

// The acts.
const (
	// ActPost: a message in the channel, a reply also sent to it, a pin,
	// an assistant's answer, typing in the channel.
	ActPost Act = iota
	// ActReply: a reply that stays in its thread, typing there.
	ActReply
	// ActReact: a reaction.
	ActReact
	// ActUpload: a file for a message to come, a post or a reply.
	ActUpload
	// ActAnswer: answering a message's buttons or form, which the message
	// asked of its readers.
	ActAnswer
)

// ActOf is the act of a new message: a post, or a reply that stays in
// its thread.
func ActOf(threadRootID uuid.UUID, alsoInChannel bool) Act {
	if threadRootID == (uuid.UUID{}) || alsoInChannel {
		return ActPost
	}
	return ActReply
}

// ErrNotPoster: the channel is an announcement channel and the caller is
// none of its owners, admins and posters, and its readers may not do
// this. It is an ErrForbidden.
var ErrNotPoster = fmt.Errorf("%w: only the channel's posters write here; readers react and reply as the channel allows", ErrForbidden)

// mayAct is the one check of a channel's posting mode: in an announcement
// channel owners and admins do everything, so do its posters; a reader
// reacts while ReaderReactions allows, replies in threads and uploads for
// them while ReaderReplies does, and answers what a message asks of it.
// An assistant is no reader: it writes only as a named poster.
func (s *Service) mayAct(ctx context.Context, a Access, act Act) error {
	p := a.Channel.Posting
	if !p.Announcement() || act == ActAnswer || a.Owner() || a.Admin() {
		return nil
	}
	kind, err := s.authorKind(ctx, a.Caller.UserID)
	if err != nil {
		return err
	}
	poster, err := s.poster(ctx, a.Channel.ID, a.Caller, kind)
	switch {
	case err != nil:
		return err
	case poster:
		return nil
	case kind == identity.KindAssistant:
		return ErrNotPoster
	case act == ActReact && p.ReaderReactions, (act == ActReply || act == ActUpload) && p.ReaderReplies:
		return nil
	}
	return ErrNotPoster
}

// poster reports whether the caller of kind is on the channel's poster
// list: named, or a person in a named group. A guest (docs/explanation/guests.md) and an
// assistant or service account post only when named themselves, never
// through a group, as no group brings them into a channel either.
func (s *Service) poster(ctx context.Context, channelID uuid.UUID, p identity.Principal, kind identity.Kind) (bool, error) {
	posters, err := s.store.ChannelPosters(ctx, channelID)
	if err != nil {
		return false, err
	}
	var groups []uuid.UUID
	for _, x := range posters {
		switch {
		case x.Kind == PosterAccount && x.ID == p.UserID:
			return true, nil
		case x.Kind == PosterGroup:
			groups = append(groups, x.ID)
		}
	}
	if len(groups) == 0 || kind != identity.KindPerson || p.Guest() {
		return false, nil
	}
	members, err := s.workspace.groups.GroupMembers(ctx, groups)
	if err != nil {
		return false, fmt.Errorf("look up the posters' groups: %w", err)
	}
	for _, people := range members {
		if slices.Contains(people, p.UserID) {
			return true, nil
		}
	}
	return false, nil
}

// MayAct is nil when the caller of a may do act under the channel's
// posting mode (mayAct); Postable checks it with the rest, a sealed
// message and an edit check it alone.
func (k Kernel) MayAct(ctx context.Context, a Access, act Act) error { return k.s.mayAct(ctx, a, act) }

// Acting is ctx with the account as its caller (Service.Acting).
func (k Kernel) Acting(ctx context.Context, userID uuid.UUID) (context.Context, error) {
	return k.s.Acting(ctx, userID)
}

// AssistantPosts is nil when the assistant may write its answers in c:
// any channel but an announcement one, where only as a named poster
// (ErrNotPoster). It checks no caller: a wake and an asked assistant's
// answer check it for the assistant before they open the answer.
func (k Kernel) AssistantPosts(ctx context.Context, c Channel, assistantID uuid.UUID) error {
	if !c.Posting.Announcement() {
		return nil
	}
	poster, err := k.s.poster(ctx, c.ID, identity.Principal{UserID: assistantID}, identity.KindAssistant)
	if err != nil || poster {
		return err
	}
	return ErrNotPoster
}

// mayPost reports whether the caller may post messages in the channel of
// a under its posting mode, for its view (ChannelView.MayPost).
func (s *Service) mayPost(ctx context.Context, a Access) (bool, error) {
	if !a.Joined() {
		return false, nil
	}
	switch err := s.mayAct(ctx, a, ActPost); {
	case err == nil:
		return true, nil
	case errors.Is(err, ErrNotPoster):
		return false, nil
	default:
		return false, err
	}
}

// Posters lists the poster list of a channel the caller may read.
func (s *Service) Posters(ctx context.Context, channelID uuid.UUID) ([]Poster, error) {
	if _, err := s.accessTo(ctx, channelID); err != nil {
		return nil, err
	}
	return s.store.ChannelPosters(ctx, channelID)
}

// Once is what makes a post happen once for a request's Idempotency-Key
// (api.Posting).
type Once interface {
	// Key names the request to its retries; "" for one without a key.
	Key() string
	// Posted is the message an earlier request with the key posted; zero
	// for none.
	Posted() uuid.UUID
	// Note names the message in its post's transaction, and fails the post
	// when the key posted one meanwhile.
	Note(ctx context.Context, messageID uuid.UUID) error
}

// NewMessage is what a message is posted with. A reply names its thread's
// first message and may be shown in the channel too. Its text may be
// empty when it attaches the caller's uploads to that channel.
type NewMessage struct {
	// ID, when set, is the new message's id and makes posting idempotent:
	// a message of the caller with this id is returned as it is. The
	// scheduler retries a send with the same id (internal/modules/schedule).
	//
	// Without it the id is made in the post's transaction, once it holds
	// the member and the thread. Lists and read positions follow the ids,
	// so a preset one, made before, stands below what others posted since:
	// whoever read up to one of those has this one as read (README.md,
	// "Order and unread go by id"). One derived from what it is for is
	// MessageIDAt's.
	ID uuid.UUID
	// ReplyID is the replyId of the call an agent answers with the message:
	// where it is no member, the message's id; where it is, only which
	// call the message answers.
	ReplyID uuid.UUID
	// Once, when set, is the request's Idempotency-Key: a message it
	// posted already is returned as it is, and a new one is named in its
	// post's transaction, so the key posts one message whatever is lost
	// after the commit.
	Once          Once
	Markdown      string
	ThreadRootID  uuid.UUID
	AlsoInChannel bool
	AttachmentIDs []uuid.UUID
	// Origin marks a message relayed from the other side of a shared
	// channel; only the integrations module sets it, never the API. Its
	// text must mention nobody (mentions.Escape).
	Origin Origin
	// NoPreviews is a relayed copy's Message.NoPreviews, as its origin
	// decided; only with Origin.
	NoPreviews bool
	// AgentDepth is how many A2A hops led to the message, 0 to
	// MaxAgentDepth; an outside agent's endpoint declares it, so the runs
	// that answer hand no more to other agents than the chain allows.
	AgentDepth int
	// Persona is the name and icon an integration's or a channel's
	// workflow's account posts under, set only after its webhook allowed
	// it (a person's own workflow never does: it posts as them).
	Persona *Persona
	// Automation marks the message as posted by the author's own workflow
	// on their behalf; only the workflows module sets it, for the person
	// whose workflow it runs, never the API.
	Automation *Automation
	// Command is the command that set the message off; only the workflows
	// module sets it, never the API.
	Command *Command
	// Run is the workflow run that posts the message, which the answers it
	// asks for are an effect of; only the workflows module sets it, never
	// the API.
	Run WorkflowRun
	// Asks is the agent a workflow's agent step asks with the message; only
	// the workflows module sets it, never the API.
	Asks *AgentAsk
	// Cards are the structured blocks under the text that an incoming
	// webhook or an import gave it (CheckCards); nil for most messages.
	Cards []rich.Card
	// Interaction gives the message buttons and a form; its text may then
	// be empty.
	Interaction *NewInteraction
	// Poll makes the message a poll whose question is its text; the
	// polls part derives Interaction from it (polls.Prepare).
	Poll *NewPoll
	// Priority marks a thread's first message important or urgent and may
	// ask its readers to acknowledge it; a reply takes none.
	Priority Priority
	// Sealed is the message of an end-to-end encrypted channel, which
	// then has no Markdown, interaction or cards; nil elsewhere.
	Sealed *Sealed
	// SealedPoll makes a sealed message a poll whose question and options
	// are in its ciphertext; only with Sealed (polls.PrepareSealed).
	SealedPoll *NewSealedPoll
}

// Structured reports whether n carries more than text and files that the
// server builds or shows: a form, a poll or cards. A sealed poll
// (SealedPoll) is none: the server shows nothing of it but its modes.
func (n NewMessage) Structured() bool {
	return n.Interaction != nil || n.Poll != nil || len(n.Cards) > 0
}

// MessageIDAt is the id of the message of key posted at at (NewMessage.ID):
// the same for the same two, so a job that runs again finds its message.
// Lists and read positions follow the ids (README.md, "Order and unread go
// by id"), so it is a UUIDv7 of that time, to the millisecond, its random
// part taken from the key: a hash alone would stand anywhere, mostly after
// every later message, which whoever read it would never have as unread.
// at must be about when it is posted: what others posted since would
// stand below it, and it would count as read to who read theirs. A job
// that runs again passes the same, or finds the id it kept.
func MessageIDAt(at time.Time, key ...string) uuid.UUID {
	h := sha256.Sum256([]byte(strings.Join(key, "\x00")))
	var id uuid.UUID
	var ms [8]byte
	binary.BigEndian.PutUint64(ms[:], uint64(at.UnixMilli()))
	copy(id[:6], ms[2:])
	copy(id[6:], h[:10])
	id[6] = 0x70 | id[6]&0x0f
	id[8] = 0x80 | id[8]&0x3f
	return id
}
