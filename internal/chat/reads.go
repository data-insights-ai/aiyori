// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Message returns one message with its text, thread and files, to a reader of
// its channel.
func (s *Service) Message(ctx context.Context, id uuid.UUID) (MessageView, error) {
	m, a, err := s.readMessage(ctx, id)
	if err != nil {
		return MessageView{}, err
	}
	page, err := s.page(ctx, a.Channel, []Message{m}, 1)
	if err != nil {
		return MessageView{}, err
	}
	return page.Items[0], nil
}

// MaxMessagesByID is how many messages one MessagesByID reads at most: the
// most reminders a person keeps (api/openapi.yaml getMessages).
const MaxMessagesByID = 200

// MessagesByID returns those of ids the caller reads, in the order asked,
// each checked as Message is, and the others as unavailable: one that does
// not exist, is in a channel the caller does not read or is outside a
// limited key's channels does not fail the read of the rest. It reads each
// channel once, however many of the messages are in it.
func (s *Service) MessagesByID(ctx context.Context, ids []uuid.UUID) (views []MessageView, unavailable []uuid.UUID, err error) {
	if len(ids) == 0 || len(ids) > MaxMessagesByID {
		return nil, nil, fmt.Errorf("%w: messageIds: 1 to %d ids", ErrInvalidInput, MaxMessagesByID)
	}
	found, err := s.store.MessagesByID(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	byChannel := map[uuid.UUID][]Message{}
	for _, m := range found {
		byChannel[m.ChannelID] = append(byChannel[m.ChannelID], m)
	}
	readable := make(map[uuid.UUID]MessageView, len(found))
	for channelID, messages := range byChannel {
		a, err := s.access(ctx, channelID)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		messages = a.Within(messages)
		page, err := s.page(ctx, a.Channel, messages, len(messages))
		if err != nil {
			return nil, nil, err
		}
		for _, v := range page.Items {
			readable[v.ID] = v
		}
	}
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if v, ok := readable[id]; ok {
			views = append(views, v)
		} else {
			unavailable = append(unavailable, id)
		}
	}
	return views, unavailable, nil
}

// page cuts listed messages to a page and adds their text, threads,
// files and reactions.
func (s *Service) page(ctx context.Context, c Channel, messages []Message, limit int) (Page[MessageView], error) {
	page := PageOf(messages, limit, func(m Message) uuid.UUID { return m.ID })
	views, err := s.bodies(ctx, c, page.Items)
	if err != nil {
		return Page[MessageView]{}, err
	}
	var roots []uuid.UUID
	for _, m := range page.Items {
		if !m.Reply() {
			roots = append(roots, m.ID)
		}
	}
	if len(roots) > 0 {
		threads, err := s.store.Threads(ctx, roots)
		if err != nil {
			return Page[MessageView]{}, err
		}
		for i := range views {
			views[i].Thread = threads[views[i].ID]
		}
	}
	if err := s.withAttachments(ctx, c.ID, views); err != nil {
		return Page[MessageView]{}, err
	}
	if err := s.withReactions(ctx, views); err != nil {
		return Page[MessageView]{}, err
	}
	if err := s.withAuthors(ctx, views); err != nil {
		return Page[MessageView]{}, err
	}
	if err := s.withInteractions(ctx, c, views); err != nil {
		return Page[MessageView]{}, err
	}
	if err := s.withSealedPolls(ctx, c, views); err != nil {
		return Page[MessageView]{}, err
	}
	if err := s.withSaved(ctx, views); err != nil {
		return Page[MessageView]{}, err
	}
	if err := s.withFollowing(ctx, views, roots); err != nil {
		return Page[MessageView]{}, err
	}
	if err := s.withAcknowledgements(ctx, views); err != nil {
		return Page[MessageView]{}, err
	}
	return Page[MessageView]{Items: views, Next: page.Next}, nil
}

// RootOf refuses a thread root that was not found (err) or that is no
// message of channelID to reply to (ErrNoThread), and a system message.
func RootOf(root Message, err error, channelID uuid.UUID) error {
	if err != nil || root.ChannelID != channelID || root.Reply() || root.Deleted() {
		return ErrNoThread
	}
	if root.System != nil {
		return ErrSystemMessage
	}
	return nil
}

// InChannel refuses a thread that is not one of the channel the caller
// reads (ErrNoThread); none is fine. One whose first message was deleted
// may still be read, as for an assistant's summary: who posts into it asks
// CanPost.
func (s *Service) InChannel(ctx context.Context, channelID, root uuid.UUID) error {
	if root == (uuid.UUID{}) {
		return nil
	}
	m, _, err := s.readMessage(ctx, root)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if err != nil || m.ChannelID != channelID || m.Reply() {
		return ErrNoThread
	}
	return nil
}

// withSaved marks the views the caller saved, so a client shows each
// message's save without loading the whole list.
func (s *Service) withSaved(ctx context.Context, views []MessageView) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || len(views) == 0 {
		return err
	}
	ids := make([]uuid.UUID, len(views))
	for i, v := range views {
		ids[i] = v.ID
	}
	saved, err := s.store.SavedAmong(ctx, p.UserID, ids)
	if err != nil {
		return fmt.Errorf("saved messages: %w", err)
	}
	for i := range views {
		views[i].Saved = slices.Contains(saved, views[i].ID)
	}
	return nil
}

// bodies attaches the current text and its link previews to listed
// messages of one channel.
// Message text reaches the API through it, through History and as the
// echo of Post and Edit; for an encrypted channel they carry the
// ciphertext apart (MessageView.Ciphertext), never as Markdown.
// Other modules read text in one of two ways: assistants as themselves
// through the permission-checked Message, Messages and Replies, after
// checking the channel's encryption explicitly (Channel); previews,
// notifications and export, which check no caller, through
// [Service.Bodies]. Search is chat's own: its results read text here, and
// its index (chat.message_search) is written by a trigger that skips
// encrypted channels.
// An end-to-end encrypted channel has no text on the server
// (docs/adr/0006-end-to-end-encryption.md).
func (s *Service) bodies(ctx context.Context, c Channel, messages []Message) ([]MessageView, error) {
	views := make([]MessageView, len(messages))
	var ids []uuid.UUID
	for i, m := range messages {
		views[i] = MessageView{Message: m}
		if !m.Deleted() {
			ids = append(ids, m.ID)
		}
	}
	if len(ids) == 0 {
		return views, nil
	}
	latest, err := s.store.LatestVersions(ctx, c.ID, ids)
	if err != nil {
		return nil, err
	}
	if c.Encrypted { // ciphertext only, never as text, and without previews
		for i := range views {
			views[i].Ciphertext = latest[views[i].ID].Markdown
		}
		return views, nil
	}
	previews, err := s.previews.Of(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range views {
		views[i].Markdown = latest[views[i].ID].Markdown
		views[i].Previews = previews[views[i].ID]
	}
	return views, nil
}

// MemberIDs lists the people in a conversation, for other modules
// (notifications). Like Bodies it checks no caller.
func (s *Service) MemberIDs(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	members, err := s.store.MembersOfChannel(ctx, channelID)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(members))
	for i, m := range members {
		ids[i] = m.UserID
	}
	return ids, nil
}

// MemberCount is how many people are in a conversation, counted no
// further than most, for other modules that only ask whether it is
// small; none for one that is gone. Like MemberIDs it checks no caller.
func (s *Service) MemberCount(ctx context.Context, channelID uuid.UUID, most int) (int, error) {
	return s.store.CountMembersUpTo(ctx, channelID, most)
}

// MembersAmong keeps those of ids who are in a conversation, for other
// modules that ask about a few people (notifications): it reads their
// memberships, not the conversation's members. Like MemberIDs it checks
// no caller.
func (s *Service) MembersAmong(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return s.store.MembersAmong(ctx, channelID, ids)
}

// OwnerIDs lists the owners of a conversation, for other modules that
// tell them of what is bound to it outside any request. Like MemberIDs
// it checks no caller.
func (s *Service) OwnerIDs(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	return s.store.OwnersOfChannel(ctx, channelID)
}

// ReadStates reports whether each of userIDs read a message, in the
// thread of threadRootID when it is not zero, else in the conversation
// (Store.ReadStates); one without a read position there is left out.
// Like MemberIDs it checks no caller: notify asks it so that a
// notification about a message the person read already (the conversation
// was open in front of them) starts read, and web push so that it sends
// no message they read.
func (s *Service) ReadStates(ctx context.Context, channelID, threadRootID, messageID uuid.UUID, userIDs []uuid.UUID) (map[uuid.UUID]bool, error) {
	return s.store.ReadStates(ctx, channelID, threadRootID, messageID, userIDs)
}

// Bodies is the body reader for other modules that read without a
// caller (search, notifications, export): the current text of messages
// of one channel, or ErrEncrypted for an end-to-end encrypted channel.
// Ids of other channels are left out. It checks no caller; the module
// that asks decides who sees the result.
func (s *Service) Bodies(ctx context.Context, channelID uuid.UUID, messageIDs []uuid.UUID) (map[uuid.UUID]string, error) {
	c, err := s.store.ChannelByID(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if c.Encrypted {
		return nil, ErrEncrypted
	}
	latest, err := s.store.LatestVersions(ctx, channelID, messageIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]string, len(latest))
	for id, v := range latest {
		out[id] = v.Markdown
	}
	return out, nil
}

// A keyset cursor carries the sort key of a page's last item, so the next
// page continues behind it without the server looking up a row by an id
// the client sent: a cursor names nothing the caller could not see, and an
// item deleted meanwhile does not end the list. It is opaque to clients
// (base64url of the key's parts) and checked when it is read.

// keySep separates a key's parts; no part holds it (names, numbers and
// UUIDs only).
const keySep = "\n"

// EncodeKey makes the cursor of a page that ends at the item with these
// sort key parts.
func EncodeKey(parts ...string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.Join(parts, keySep)))
}

// DecodeKey reads a cursor EncodeKey made with n parts; anything else,
// text that is not UTF-8 or holds NUL among it, is ErrInvalidInput.
func DecodeKey(cursor string, n int) ([]string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || !PlainText(string(raw)) {
		return nil, paging.InvalidCursor(ErrInvalidInput)
	}
	parts := strings.Split(string(raw), keySep)
	if len(parts) != n {
		return nil, paging.InvalidCursor(ErrInvalidInput)
	}
	return parts, nil
}

// PlainText tells whether text can reach the database as given: valid
// UTF-8 without NUL, which PostgreSQL refuses (a 500 otherwise).
func PlainText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

// PageOf cuts items fetched with limit+1 into a page and its next cursor.
func PageOf[T any](items []T, limit int, id func(T) uuid.UUID) Page[T] {
	if len(items) <= limit {
		return Page[T]{Items: items}
	}
	return Page[T]{Items: items[:limit], Next: id(items[limit-1])}
}

// Paginate reads a page newest first: up to limit items (50 when it is 0
// or over 200) older than the cursor before (from the newest when zero),
// read reading one more to tell whether a next page follows. A module's
// logs page this way, as chat's lists do.
func Paginate[T any](before uuid.UUID, limit int, read func(before uuid.UUID, n int) ([]T, error), id func(T) uuid.UUID) (Page[T], error) {
	if before == (uuid.UUID{}) {
		before = uuid.Max()
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	items, err := read(before, limit+1)
	if err != nil {
		return Page[T]{}, err
	}
	return PageOf(items, limit, id), nil
}

// withFollowing marks the thread's first messages among the views whose
// thread the caller follows: as their row says, and without one as the
// first message's author, who follows it from its first reply on.
func (s *Service) withFollowing(ctx context.Context, views []MessageView, roots []uuid.UUID) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || len(roots) == 0 {
		return err
	}
	follows, err := s.store.FollowsAmong(ctx, p.UserID, roots)
	if err != nil {
		return fmt.Errorf("followed threads: %w", err)
	}
	for i := range views {
		if views[i].Reply() {
			continue
		}
		following, ok := follows[views[i].ID]
		views[i].Following = following || (!ok && views[i].AuthorID == p.UserID)
	}
	return nil
}

// IDAfter is the least UUIDv7 of the millisecond after t: every message
// id made up to t sorts before it.
func IDAfter(t time.Time) uuid.UUID {
	var id uuid.UUID
	binary.BigEndian.PutUint64(id[:8], uint64(t.UnixMilli()+1)<<16)
	return id
}

// InGroups reports whether person is in one of the groups, for a module
// that lets groups read something (a data set). Like MemberIDs it checks
// no caller.
func (s *Service) InGroups(ctx context.Context, person uuid.UUID, groups []uuid.UUID) (bool, error) {
	if len(groups) == 0 {
		return false, nil
	}
	members, err := s.workspace.groups.GroupMembers(ctx, groups)
	if err != nil {
		return false, err
	}
	for _, people := range members {
		if slices.Contains(people, person) {
			return true, nil
		}
	}
	return false, nil
}
