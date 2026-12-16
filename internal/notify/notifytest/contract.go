// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notifytest

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/availability"
	"github.com/data-insights-ai/aiyori/internal/notify/fanout"
	"github.com/data-insights-ai/aiyori/internal/notify/inbox"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// Stores is notify.Store with every part's methods, as this package's
// Store and the postgres store implement them.
type Stores interface {
	inbox.Store
	preferences.Store
	availability.Store
	fanout.Store
}

// StoreContract is what every notify.Store holds, with every part's
// methods (Stores): this package's fake in its unit test and the postgres
// store in its integration test, so the fake cannot drift from the real
// store. open returns an empty store.
func StoreContract(t *testing.T, open func(t *testing.T) Stores) {
	t.Run("settings saved in full, read by person and by keywords", func(t *testing.T) { settingsKept(t, open(t)) })
	t.Run("a lock stores the defaults, only in a transaction", func(t *testing.T) { settingsLocked(t, open(t)) })
	t.Run("those whose push level may be all", func(t *testing.T) { pushAll(t, open(t)) })
	t.Run("overrides saved, listed by channel, one of none removed", func(t *testing.T) { overrides(t, open(t)) })
	t.Run("whose do not disturb turns between two times", func(t *testing.T) { turning(t, open(t)) })
	t.Run("a notification once per request, listed newest first, counted", func(t *testing.T) { notificationsKept(t, open(t)) })
	t.Run("the unread count stops at 100", func(t *testing.T) { countBounded(t, open(t)) })
	t.Run("read: one, all by filter, and whether any is unread", func(t *testing.T) { marked(t, open(t)) })
	t.Run("seen up to a message, but not waiting answers, news or tasks", func(t *testing.T) { seen(t, open(t)) })
	t.Run("gone by message, request or conversation, each recipient once", func(t *testing.T) { goneMarked(t, open(t)) })
	t.Run("pruned by age, by conversation, and erased by person", func(t *testing.T) { pruned(t, open(t)) })
	t.Run("reactions: listed apart, read by no reading, counted by no badge", func(t *testing.T) { reactionsListed(t, open(t)) })
	t.Run("reactions: a new actor, found by request, deleted by conversation", func(t *testing.T) { reactionsChanged(t, open(t)) })
	t.Run("events only in a transaction, which keeps nothing when it fails", func(t *testing.T) { transactions(t, open(t)) })
}

// now is a time the database keeps exactly: microseconds, UTC.
var now = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)

// note is an unread notification of recipient about a new message in
// channel, from source.
func note(recipient, channel uuid.UUID, source notify.Source) notify.Notification {
	return notify.Notification{
		ID: uuid.NewV7(), RecipientID: recipient, RequestID: uuid.NewV7(), Source: source, ChannelID: channel, MessageID: uuid.NewV7(), CreatedAt: now,
	}
}

// A producer's notification for the contract: an assistant's answer, and
// one about a subject (a task, a group) beyond its message.
const sourceAnswer, sourceTask notify.Source = "assistant", "reminder"

// about is n about a subject of kind.
func about(n notify.Notification, kind string) notify.Notification {
	n.Subject = notify.Subject{Kind: kind, ID: uuid.NewV7()}
	return n
}

func insertNotes(t *testing.T, s Stores, ns ...notify.Notification) {
	t.Helper()
	for _, n := range ns {
		if ok, err := s.InsertNotification(t.Context(), n); err != nil || !ok {
			t.Fatalf("insert %+v: %v, %v", n, ok, err)
		}
	}
}

func noteIDs(ns []notify.Notification) []uuid.UUID {
	out := make([]uuid.UUID, len(ns))
	for i, n := range ns {
		out[i] = n.ID
	}
	return out
}

// readAt is when n was read, zero while unread.
func readAt(t *testing.T, s Stores, n notify.Notification) time.Time {
	t.Helper()
	got, err := s.Notification(t.Context(), n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ReadAt == nil {
		return time.Time{}
	}
	return *got.ReadAt
}

// sameNotification compares two notifications by value, their times by
// instant.
func sameNotification(a, b notify.Notification) bool {
	same := a.CreatedAt.Equal(b.CreatedAt) && a.NewsAt.Equal(b.NewsAt) && (a.ReadAt == nil) == (b.ReadAt == nil) && (a.ReadAt == nil || a.ReadAt.Equal(*b.ReadAt))
	a.CreatedAt, a.NewsAt, a.ReadAt, b.CreatedAt, b.NewsAt, b.ReadAt = time.Time{}, time.Time{}, nil, time.Time{}, time.Time{}, nil
	return same && reflect.DeepEqual(a, b)
}

func notificationsKept(t *testing.T, s Stores) {
	ctx := t.Context()
	ada, channel := uuid.NewV7(), uuid.NewV7()
	read := now.Add(time.Minute)
	full := about(note(ada, channel, sourceAnswer), "group")
	full.ThreadRootID, full.ActorID, full.ReadAt, full.Silenced, full.Answer = uuid.NewV7(), uuid.NewV7(), &read, notify.SilencedByDND, notify.AnswerFailed
	full.Line, full.Asked, full.Link = notify.Line{"en": "News in {place}", "de": "Neues in {place}"}, true, "/reminders"
	full.Priority, full.NewsAt = notify.PriorityUrgent, now
	keyword, mention := note(ada, channel, notify.SourceKeyword), note(ada, channel, notify.SourceMention)
	insertNotes(t, s, full, keyword, mention, note(uuid.NewV7(), channel, notify.SourceMention))
	if got, err := s.Notification(ctx, full.ID); err != nil || !sameNotification(got, full) {
		t.Errorf("in full: %+v, %v", got, err)
	}
	if _, err := s.Notification(ctx, uuid.NewV7()); !errors.Is(err, notify.ErrNotFound) {
		t.Errorf("none: %v", err)
	}
	again := note(ada, channel, notify.SourceMention)
	again.RequestID = mention.RequestID
	if ok, err := s.InsertNotification(ctx, again); err != nil || ok {
		t.Errorf("a request that reached her before: %v, %v", ok, err)
	}
	if list, err := s.Notifications(ctx, ada, uuid.Max(), false, 2); err != nil || !slices.Equal(noteIDs(list), []uuid.UUID{mention.ID, keyword.ID}) {
		t.Errorf("the first page, newest first: %+v, %v", list, err)
	}
	if list, _ := s.Notifications(ctx, ada, keyword.ID, false, 10); !slices.Equal(noteIDs(list), []uuid.UUID{full.ID}) {
		t.Errorf("older than the keyword: %+v", list)
	}
	if list, _ := s.Notifications(ctx, ada, uuid.Max(), true, 10); !slices.Equal(noteIDs(list), []uuid.UUID{mention.ID, keyword.ID}) {
		t.Errorf("the unread: %+v", list)
	}
	if n, err := s.UnreadCount(ctx, ada); err != nil || n != 2 {
		t.Errorf("her unread: %d, %v", n, err)
	}
}

func countBounded(t *testing.T, s Stores) {
	ada := uuid.NewV7()
	for range 101 {
		insertNotes(t, s, note(ada, uuid.NewV7(), notify.SourceMention))
	}
	if n, err := s.UnreadCount(t.Context(), ada); err != nil || n != 100 {
		t.Errorf("101 unread: %d, %v", n, err)
	}
}

func marked(t *testing.T, s Stores) {
	ctx := t.Context()
	ada, channel, other, thread := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	one, inThread, inChannel, elsewhere := note(ada, channel, notify.SourceMention), note(ada, channel, notify.SourceMention),
		note(ada, channel, notify.SourceMention), note(ada, other, notify.SourceMention)
	inThread.ThreadRootID = thread
	insertNotes(t, s, one, inThread, inChannel, elsewhere)
	if err := s.MarkRead(ctx, uuid.NewV7(), one.ID, now); !errors.Is(err, notify.ErrNotFound) {
		t.Errorf("another's: %v", err)
	}
	if err := s.MarkRead(ctx, ada, uuid.NewV7(), now); !errors.Is(err, notify.ErrNotFound) {
		t.Errorf("none: %v", err)
	}
	for _, at := range []time.Time{now, now.Add(time.Hour)} {
		if err := s.MarkRead(ctx, ada, one.ID, at); err != nil {
			t.Fatal(err)
		}
	}
	if at := readAt(t, s, one); !at.Equal(now) {
		t.Errorf("read twice keeps the first: %v", at)
	}
	for filter, want := range map[notify.Filter]bool{
		{}: true, {ChannelID: channel}: true, {ThreadRootID: thread}: true, {ChannelID: uuid.NewV7()}: false,
	} {
		if got, err := s.HasUnread(ctx, ada, filter); err != nil || got != want {
			t.Errorf("unread in %+v: %v, %v", filter, got, err)
		}
	}
	for _, filter := range []notify.Filter{{ThreadRootID: thread}, {ChannelID: channel}, {}} {
		if n, err := s.MarkAllRead(ctx, ada, filter, now); err != nil || n != 1 {
			t.Errorf("all of %+v read: %d, %v", filter, n, err)
		}
	}
	if got, err := s.HasUnread(ctx, ada, notify.Filter{}); err != nil || got {
		t.Errorf("unread after all read: %v, %v", got, err)
	}
}

func seen(t *testing.T, s Stores) {
	ctx := t.Context()
	ada, channel, thread := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	shown, reply, waiting, reminder, news := note(ada, channel, notify.SourceMention), note(ada, channel, notify.SourceMention),
		note(ada, channel, sourceAnswer), about(note(ada, channel, sourceTask), "reminder"), note(ada, channel, sourceAnswer)
	reply.ThreadRootID, waiting.Answer, news.NewsAt = thread, notify.AnswerWaiting, now.Add(time.Hour)
	upTo := uuid.NewV7()
	later, elsewhere := note(ada, channel, notify.SourceMention), note(ada, uuid.NewV7(), notify.SourceMention)
	insertNotes(t, s, shown, reply, waiting, reminder, news, later, elsewhere)
	reading := notify.Seen{UserID: ada, ChannelID: channel, UpTo: upTo}
	if n, err := s.MarkSeen(ctx, reading, now); err != nil || n != 1 || readAt(t, s, shown).IsZero() {
		t.Errorf("a reading at now, the one shown: %d, %v", n, err)
	}
	reading.At = now.Add(2 * time.Hour)
	if n, err := s.MarkSeen(ctx, reading, now); err != nil || n != 1 || readAt(t, s, news).IsZero() {
		t.Errorf("a reading after the answer closed: %d, %v", n, err)
	}
	inThread := notify.Seen{UserID: ada, ChannelID: channel, ThreadRootID: thread, UpTo: uuid.Max()}
	if n, err := s.MarkSeen(ctx, inThread, now); err != nil || n != 1 || readAt(t, s, reply).IsZero() {
		t.Errorf("the thread read: %d, %v", n, err)
	}
	for _, n := range []notify.Notification{waiting, reminder, later, elsewhere} {
		if !readAt(t, s, n).IsZero() {
			t.Errorf("read by the reading: %+v", n)
		}
	}
}

func goneMarked(t *testing.T, s Stores) {
	ctx := t.Context()
	ada, bob, channel := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	adas, bobs, item := note(ada, channel, notify.SourceMention), note(bob, channel, notify.SourceMention), about(note(ada, channel, "actionItem"), "actionItem")
	bobs.MessageID, item.MessageID = adas.MessageID, adas.MessageID
	request, joined, left := note(ada, uuid.NewV7(), sourceTask), about(note(ada, channel, "groupJoined"), "group"), note(ada, channel, notify.SourceMention)
	paused := note(ada, channel, "observerPaused")
	joined.MessageID, paused.MessageID = uuid.UUID{}, uuid.UUID{}
	insertNotes(t, s, adas, bobs, item, request, joined, left, paused, note(bob, channel, notify.SourceMention))
	if people, err := s.MarkGone(ctx, notify.Gone{MessageID: adas.MessageID, ChannelID: channel}, now); err != nil ||
		!slices.Equal(people, slices.SortedFunc(slices.Values([]uuid.UUID{ada, bob}), uuid.UUID.Compare)) || !readAt(t, s, item).IsZero() {
		t.Errorf("a deleted message's, but not one about a subject, by recipient: %v, %v", people, err)
	}
	gone := notify.Gone{UserID: ada, RequestID: request.RequestID}
	if people, err := s.MarkGone(ctx, gone, now); err != nil || !slices.Equal(people, []uuid.UUID{ada}) {
		t.Errorf("a request's: %v, %v", people, err)
	}
	if people, err := s.MarkGone(ctx, gone, now); err != nil || len(people) != 0 {
		t.Errorf("a request's again: %v, %v", people, err)
	}
	if people, err := s.MarkGone(ctx, notify.Gone{UserID: ada, ChannelID: channel}, now); err != nil || !slices.Equal(people, []uuid.UUID{ada}) ||
		readAt(t, s, left).IsZero() || readAt(t, s, paused).IsZero() || !readAt(t, s, joined).IsZero() {
		t.Errorf("a left conversation's, an observer's pause too, but not a group's news: %v, %v", people, err)
	}
	if unread, _ := s.UnreadCount(ctx, bob); unread != 1 {
		t.Errorf("bob's in the conversation she left: %d", unread)
	}
}

func pruned(t *testing.T, s Stores) {
	ctx := t.Context()
	ada, bob, channel := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	cut := now.Add(time.Hour)
	mention := func(of, in uuid.UUID) notify.Notification { return note(of, in, notify.SourceMention) }
	old, readEarly, fresh := mention(ada, uuid.NewV7()), mention(ada, uuid.NewV7()), mention(ada, uuid.NewV7())
	readEarly.CreatedAt, readEarly.ReadAt, fresh.CreatedAt = cut, &now, cut
	insertNotes(t, s, old, readEarly, fresh)
	for _, want := range []int{1, 1, 0} {
		if n, err := s.Prune(ctx, cut, cut, 1); err != nil || n != want {
			t.Errorf("a batch of one: %d, %v; want %d", n, err, want)
		}
	}
	if _, err := s.Notification(ctx, fresh.ID); err != nil {
		t.Errorf("the fresh one: %v", err)
	}
	inChannel, alsoIn, freshIn, outside := mention(ada, channel), mention(bob, channel), mention(ada, channel), mention(bob, uuid.NewV7())
	freshIn.CreatedAt = cut
	insertNotes(t, s, inChannel, alsoIn, freshIn, outside)
	for _, want := range []int{1, 1, 0} {
		if n, err := s.PruneChannel(ctx, channel, cut, 1); err != nil || n != want {
			t.Errorf("a batch of the conversation's: %d, %v; want %d", n, err, want)
		}
	}
	saveSettings(t, s, settingsOf(ada, notify.LevelAll), settingsOf(bob, notify.LevelAll))
	for _, user := range []uuid.UUID{ada, bob} {
		if err := s.SaveChannelSettings(ctx, user, notify.ChannelSettings{ChannelID: channel, Muted: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.EraseRecipient(ctx, ada); err != nil {
		t.Fatal(err)
	}
	settings, _ := s.SettingsOf(ctx, []uuid.UUID{ada, bob})
	overrides, _ := s.ChannelSettingsOf(ctx, channel, []uuid.UUID{ada, bob})
	if list, _ := s.Notifications(ctx, ada, uuid.Max(), false, 10); len(list) != 0 || !slices.Equal(slices.Collect(maps.Keys(settings)), []uuid.UUID{bob}) ||
		!slices.Equal(slices.Collect(maps.Keys(overrides)), []uuid.UUID{bob}) {
		t.Errorf("after her erasure: %+v, %+v, %+v", list, settings, overrides)
	}
	if _, err := s.Notification(ctx, outside.ID); err != nil {
		t.Errorf("bob's: %v", err)
	}
}

func transactions(t *testing.T, s Stores) {
	ctx := t.Context()
	ada := uuid.NewV7()
	event := notify.UserEvent(notify.SettingsChanged, ada)
	if err := s.Emit(ctx, event); err == nil {
		t.Error("an event outside a transaction was taken; it would go out with no change")
	}
	n := note(ada, uuid.NewV7(), notify.SourceMention)
	boom := errors.New("boom")
	err := s.InTx(ctx, func(ctx context.Context, tx notify.Store) error {
		if err := tx.(Stores).SaveSettings(ctx, settingsOf(ada, notify.LevelAll), now); err != nil {
			return err
		}
		if _, err := tx.(Stores).InsertNotification(ctx, n); err != nil {
			return err
		}
		if err := tx.Emit(ctx, event); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("the transaction: %v", err)
	}
	if _, err := s.Notification(ctx, n.ID); !errors.Is(err, notify.ErrNotFound) {
		t.Errorf("the failed transaction's notification: %v", err)
	}
	if got, err := s.SettingsOf(ctx, []uuid.UUID{ada}); err != nil || len(got) != 0 {
		t.Errorf("the failed transaction's settings: %+v, %v", got, err)
	}
}

// reactionEntry is an unread entry of recipient about reactions in channel.
func reactionEntry(recipient, channel uuid.UUID) notify.Notification {
	n := note(recipient, channel, notify.SourceReaction)
	n.RequestID, n.ActorID, n.NewsAt = notify.ReactionRequestID(n.MessageID, recipient), uuid.NewV7(), now
	return n
}

func reactionsListed(t *testing.T, s Stores) {
	ctx := t.Context()
	ada, channel, other, thread := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	entry := func(channel uuid.UUID) notify.Notification { return reactionEntry(ada, channel) }
	inChannel, inThread, elsewhere, mention := entry(channel), entry(channel), entry(other), note(ada, channel, notify.SourceMention)
	inThread.ThreadRootID = thread
	insertNotes(t, s, inChannel, inThread, elsewhere, mention)
	if n, err := s.UnreadCount(ctx, ada); err != nil || n != 1 {
		t.Errorf("counted: %d, %v; want the mention alone", n, err)
	}
	if list, err := s.UnreadOf(ctx, ada, true, 10); err != nil || !slices.Equal(noteIDs(list), []uuid.UUID{elsewhere.ID, inThread.ID, inChannel.ID}) {
		t.Errorf("the unread reactions, newest first: %+v, %v", list, err)
	}
	if list, err := s.UnreadOf(ctx, ada, false, 10); err != nil || !slices.Equal(noteIDs(list), []uuid.UUID{mention.ID}) {
		t.Errorf("the others: %+v, %v", list, err)
	}
	if list, _ := s.UnreadOf(ctx, ada, true, 1); !slices.Equal(noteIDs(list), []uuid.UUID{elsewhere.ID}) {
		t.Errorf("their own limit: %+v", list)
	}
	if n, err := s.MarkSeen(ctx, notify.Seen{UserID: ada, ChannelID: channel, UpTo: uuid.Max()}, now); err != nil || n != 1 {
		t.Errorf("reading the conversation: %d, %v; want the mention alone", n, err)
	}
	if n, err := s.MarkSeen(ctx, notify.Seen{UserID: ada, ChannelID: channel, ThreadRootID: thread, UpTo: uuid.Max()}, now); err != nil || n != 0 {
		t.Errorf("reading the thread: %d, %v; want none", n, err)
	}
}

func reactionsChanged(t *testing.T, s Stores) {
	ctx := t.Context()
	ada, channel, other := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	inChannel, inThread, elsewhere, mention := reactionEntry(ada, channel), reactionEntry(ada, channel), reactionEntry(ada, other),
		note(ada, channel, notify.SourceMention)
	insertNotes(t, s, inChannel, inThread, elsewhere, mention)
	newest := uuid.NewV7()
	err := s.InTx(ctx, func(ctx context.Context, tx notify.Store) error {
		own := tx.(fanout.Store)
		if err := own.LockRequest(ctx, inChannel.RequestID); err != nil {
			return err
		}
		return own.SetActor(ctx, inChannel.ID, newest)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.RequestNotification(ctx, ada, inChannel.RequestID); err != nil || got.ActorID != newest || !got.Unread() {
		t.Errorf("a new actor: %+v, %v", got, err)
	}
	if _, err := s.RequestNotification(ctx, uuid.NewV7(), inChannel.RequestID); !errors.Is(err, notify.ErrNotFound) {
		t.Errorf("another's: %v", err)
	}
	if n, err := s.DeleteReactionEntries(ctx, ada, other); err != nil || n != 1 {
		t.Errorf("of one conversation: %d, %v", n, err)
	}
	if n, err := s.DeleteReactionEntries(ctx, ada, uuid.UUID{}); err != nil || n != 2 {
		t.Errorf("all: %d, %v", n, err)
	}
	if err := s.DeleteNotification(ctx, mention.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Notification(ctx, mention.ID); !errors.Is(err, notify.ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
}
