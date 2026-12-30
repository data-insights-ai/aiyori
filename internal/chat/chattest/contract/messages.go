// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// messagesCases are what a chat.Store holds of messages, their versions,
// threads and mentions.
var messagesCases = cases{
	{"a message is stored once with every field, and read back", storedMessages},
	{"an edit and a delete are marked", editedAndDeleted},
	{"versions are numbered, the latest is the text", versions},
	{"threads sum up their replies and know who takes part", threads},
	{"mentions and a broadcast are recorded per message", mentions},
}

// post stores a message by author in the channel at minute; a non-zero
// root makes it a reply in that thread.
func post(t *testing.T, s Store, channelID, author, root uuid.UUID, minute int) chat.Message {
	t.Helper()
	m := chat.Message{ID: uuid.NewV7(), ChannelID: channelID, AuthorID: author, CreatedAt: at(minute), ThreadRootID: root}
	if err := s.InsertMessage(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	return m
}

// insertedOnce stores m and refuses a copy of it under a new id with want.
func insertedOnce(t *testing.T, s Store, m chat.Message, want error) {
	t.Helper()
	if err := s.InsertMessage(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	m.ID = uuid.NewV7()
	if err := s.InsertMessage(t.Context(), m); !errors.Is(err, want) {
		t.Errorf("%+v again under a new id: %v, want %v", m, err, want)
	}
}

func storedMessages(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	quoted := post(t, s, c.ID, bob, uuid.UUID{}, 2)
	full := chat.Message{
		ID: uuid.NewV7(), ChannelID: c.ID, AuthorID: ada, CreatedAt: at(3), AgentDepth: 2,
		Quote:    chat.Quote{MessageID: quoted.ID, AuthorID: bob, CreatedAt: quoted.CreatedAt},
		Priority: chat.Priority{Level: chat.PriorityUrgent, RequestAck: true},
		System:   &chat.System{Kind: chat.SystemAdded, UserID: bob},
		Persona:  &chat.Persona{Name: "Build", Emoji: "🔧"},
		Cards:    []rich.Card{{Title: "Deploy"}},
		Command:  &chat.Command{UserID: ada, Text: "/deploy now", Workflow: "Deploy"},
	}
	if err := s.InsertMessage(ctx, full); err != nil {
		t.Fatal(err)
	}
	got, err := s.MessageByID(ctx, full.ID)
	got = inUTC(got)
	got.Seq = 0
	if err != nil || !reflect.DeepEqual(got, full) {
		t.Errorf("read back:\n%+v, %v\nwant\n%+v", got, err, full)
	}
	if err := s.InsertMessage(ctx, full); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("the same id again: %v", err)
	}
	relayed := chat.Message{
		ID: uuid.NewV7(), ChannelID: c.ID, AuthorID: bob, CreatedAt: at(4),
		Origin: chat.Origin{ID: uuid.NewV7(), AuthorID: uuid.NewV7(), AuthorName: "Eve", ChangedAt: at(4)},
	}
	insertedOnce(t, s, relayed, chat.ErrConflict) // the same origin again
	answer := chat.Message{
		ID: uuid.NewV7(), ChannelID: c.ID, AuthorID: bob, CreatedAt: at(5),
		Answer: chat.Answer{State: chat.AnswerQueued, For: ada, To: full.ID},
	}
	insertedOnce(t, s, answer, chat.ErrAnsweredOnce) // a second answer to the message
	if _, err := s.MessageByID(ctx, uuid.NewV7()); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an unknown message: %v", err)
	}
	byID, err := s.MessagesByID(ctx, []uuid.UUID{quoted.ID, uuid.NewV7(), full.ID})
	if err != nil || !sameSet(messageIDs(byID), []uuid.UUID{quoted.ID, full.ID}) {
		t.Errorf("by ids: %v, %v", messageIDs(byID), err)
	}
	err = s.InTx(ctx, func(ctx context.Context, tx chat.Store) error {
		m, err := tx.MessageForUpdate(ctx, quoted.ID)
		if err != nil || m.AuthorID != bob {
			t.Errorf("for update: %+v, %v", m, err)
		}
		_, err = tx.MessageForUpdate(ctx, uuid.NewV7())
		return err
	})
	if !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an unknown message for update: %v", err)
	}
}

func editedAndDeleted(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	m := post(t, s, c.ID, ada, uuid.UUID{}, 2)
	if err := s.MarkEdited(ctx, m.ID, at(3)); err != nil {
		t.Fatal(err)
	}
	if got := must(s.MessageByID(ctx, m.ID))(t); got.EditedAt == nil || !got.EditedAt.Equal(at(3)) || got.DeletedAt != nil {
		t.Errorf("edited: %+v", got)
	}
	carded := chat.Message{ID: uuid.NewV7(), ChannelID: c.ID, AuthorID: ada, CreatedAt: at(4), Cards: []rich.Card{{Title: "Deploy"}},
		Command: &chat.Command{UserID: ada, Text: "/deploy now", Workflow: "Deploy"}}
	if err := s.InsertMessage(ctx, carded); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkDeleted(ctx, carded.ID, at(5)); err != nil {
		t.Fatal(err)
	}
	if got := must(s.MessageByID(ctx, carded.ID))(t); got.DeletedAt == nil || !got.DeletedAt.Equal(at(5)) || got.Cards != nil || got.Command != nil {
		t.Errorf("deleted, without its cards and command: %+v", got)
	}
}

func versions(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	other := channel(t, s, chat.KindPublic, "other", ada, 1)
	m, plain, elsewhere := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, other.ID, ada, uuid.UUID{}, 2)
	for i, text := range []string{"first", "second"} {
		if err := s.InsertVersion(ctx, chat.Version{MessageID: m.ID, Number: i + 1, Markdown: text, CreatedAt: at(3 + i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.InsertVersion(ctx, chat.Version{MessageID: elsewhere.ID, Number: 1, Markdown: "elsewhere", CreatedAt: at(3)}); err != nil {
		t.Fatal(err)
	}
	all, err := s.VersionsOfMessage(ctx, m.ID)
	want := []chat.Version{{MessageID: m.ID, Number: 1, Markdown: "first", CreatedAt: at(3)}, {MessageID: m.ID, Number: 2, Markdown: "second", CreatedAt: at(4)}}
	if err != nil || !reflect.DeepEqual(versionsInUTC(all), want) {
		t.Errorf("versions: %+v, %v", all, err)
	}
	latest, err := s.LatestVersions(ctx, c.ID, []uuid.UUID{m.ID, plain.ID, elsewhere.ID})
	if err != nil || len(latest) != 1 || versionsInUTC([]chat.Version{latest[m.ID]})[0] != want[1] {
		t.Errorf("latest, of the channel's messages with one: %+v, %v", latest, err)
	}
	if err := s.DeleteVersions(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if all, err := s.VersionsOfMessage(ctx, m.ID); err != nil || len(all) != 0 {
		t.Errorf("versions after deleting them: %+v, %v", all, err)
	}
}

func threads(t *testing.T, s Store) {
	ctx, ada, bob, eve := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	join(t, s, c.ID, bob, chat.RoleMember, 1)
	join(t, s, c.ID, eve, chat.RoleMember, 1)
	root, quiet := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 2)
	post(t, s, c.ID, bob, root.ID, 3)
	gone := post(t, s, c.ID, eve, root.ID, 4)
	if err := s.MarkDeleted(ctx, gone.ID, at(5)); err != nil {
		t.Fatal(err)
	}
	sums, err := s.Threads(ctx, []uuid.UUID{root.ID, quiet.ID})
	if err != nil || len(sums) != 1 || sums[root.ID].Replies != 1 || !sums[root.ID].LastReplyAt.Equal(at(3)) {
		t.Errorf("threads, without deleted replies: %+v, %v", sums, err)
	}
	if who, err := s.ThreadParticipants(ctx, root.ID); err != nil || !sameSet(who, []uuid.UUID{ada, bob, eve}) {
		t.Errorf("participants, the deleted reply's author too: %v, %v", who, err)
	}
	if err := s.DeleteMembers(ctx, c.ID, []uuid.UUID{bob}); err != nil {
		t.Fatal(err)
	}
	if who, err := s.ThreadParticipants(ctx, root.ID); err != nil || !sameSet(who, []uuid.UUID{ada, eve}) {
		t.Errorf("participants, without who left: %v, %v", who, err)
	}
}

func mentions(t *testing.T, s Store) {
	ctx, ada, bob, eve := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	m := post(t, s, c.ID, ada, uuid.UUID{}, 2)
	if err := s.InsertMentions(ctx, m, []uuid.UUID{bob, eve}); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertMentions(ctx, m, []uuid.UUID{bob}); err != nil {
		t.Errorf("a recorded mention again: %v", err)
	}
	if got, err := s.MentionsOfMessage(ctx, m.ID); err != nil || !slices.Equal(got, sorted(bob, eve)) {
		t.Errorf("mentions: %v, %v", got, err)
	}
	if err := s.DeleteMentions(ctx, m.ID, []uuid.UUID{eve}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.MentionsOfMessage(ctx, m.ID); err != nil || !slices.Equal(got, []uuid.UUID{bob}) {
		t.Errorf("mentions after deleting eve's: %v, %v", got, err)
	}
	if b, err := s.BroadcastOf(ctx, m.ID); err != nil || b != "" {
		t.Errorf("no broadcast: %q, %v", b, err)
	}
	for _, b := range []chat.Broadcast{chat.BroadcastHere, chat.BroadcastChannel} {
		if err := s.SetBroadcast(ctx, m, b); err != nil {
			t.Fatal(err)
		}
		if got, err := s.BroadcastOf(ctx, m.ID); err != nil || got != b {
			t.Errorf("broadcast: %q, %v; want %q", got, err, b)
		}
	}
	if err := s.SetBroadcast(ctx, m, ""); err != nil {
		t.Fatal(err)
	}
	if b, err := s.BroadcastOf(ctx, m.ID); err != nil || b != "" {
		t.Errorf("the broadcast removed: %q, %v", b, err)
	}
}

func messageIDs(ms []chat.Message) []uuid.UUID {
	out := make([]uuid.UUID, len(ms))
	for i, m := range ms {
		out[i] = m.ID
	}
	return out
}

// inUTC is m with its times in UTC, as the fake keeps them: the database
// answers in the session's zone.
func inUTC(m chat.Message) chat.Message {
	m.CreatedAt, m.Quote.CreatedAt = m.CreatedAt.UTC(), m.Quote.CreatedAt.UTC()
	m.Origin.ChangedAt, m.Answer.ClosedAt = m.Origin.ChangedAt.UTC(), m.Answer.ClosedAt.UTC()
	for _, p := range []**time.Time{&m.EditedAt, &m.DeletedAt} {
		if *p != nil {
			u := (*p).UTC()
			*p = &u
		}
	}
	return m
}

func versionsInUTC(vs []chat.Version) []chat.Version {
	out := slices.Clone(vs)
	for i := range out {
		out[i].CreatedAt = out[i].CreatedAt.UTC()
	}
	return out
}

// historyCases are what a history.Store holds of a conversation's and a
// thread's messages, paged both ways.
var historyCases = cases{
	{"a channel lists its messages and the replies sent to it, both ways", channelHistory},
	{"a thread lists its replies, both ways", threadHistory},
	{"an invocation's bounds fill a page with what its grant reads", readBoundHistory},
}

func channelHistory(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	other := channel(t, s, chat.KindPublic, "other", ada, 1)
	first := post(t, s, c.ID, ada, uuid.UUID{}, 2)
	post(t, s, c.ID, ada, first.ID, 3)
	shown := chat.Message{ID: uuid.NewV7(), ChannelID: c.ID, AuthorID: ada, CreatedAt: at(4), ThreadRootID: first.ID, AlsoInChannel: true}
	if err := s.InsertMessage(ctx, shown); err != nil {
		t.Fatal(err)
	}
	last := post(t, s, c.ID, ada, uuid.UUID{}, 5)
	post(t, s, other.ID, ada, uuid.UUID{}, 6)
	if got := messageIDs(must(s.MessagesOfChannel(ctx, c.ID, uuid.Max(), 10, nil))(t)); !slices.Equal(got, []uuid.UUID{last.ID, shown.ID, first.ID}) {
		t.Errorf("newest first, without a reply kept in its thread: %v", got)
	}
	if got := messageIDs(must(s.MessagesOfChannel(ctx, c.ID, last.ID, 1, nil))(t)); !slices.Equal(got, []uuid.UUID{shown.ID}) {
		t.Errorf("one older than the last: %v", got)
	}
	if got := messageIDs(must(s.MessagesOfChannelAfter(ctx, c.ID, uuid.UUID{}, 10, nil))(t)); !slices.Equal(got, []uuid.UUID{first.ID, shown.ID, last.ID}) {
		t.Errorf("oldest first: %v", got)
	}
	if got := messageIDs(must(s.MessagesOfChannelAfter(ctx, c.ID, first.ID, 1, nil))(t)); !slices.Equal(got, []uuid.UUID{shown.ID}) {
		t.Errorf("one newer than the first: %v", got)
	}
}

func threadHistory(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	root, other := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 2)
	one, two, three := post(t, s, c.ID, ada, root.ID, 3), post(t, s, c.ID, ada, root.ID, 4), post(t, s, c.ID, ada, root.ID, 5)
	post(t, s, c.ID, ada, other.ID, 6)
	if got := messageIDs(must(s.RepliesOf(ctx, root.ID, uuid.Max(), 10, nil))(t)); !slices.Equal(got, []uuid.UUID{three.ID, two.ID, one.ID}) {
		t.Errorf("replies newest first: %v", got)
	}
	if got := messageIDs(must(s.RepliesOf(ctx, root.ID, three.ID, 1, nil))(t)); !slices.Equal(got, []uuid.UUID{two.ID}) {
		t.Errorf("one older than the third: %v", got)
	}
	if got := messageIDs(must(s.RepliesOfAfter(ctx, root.ID, one.ID, 10, nil))(t)); !slices.Equal(got, []uuid.UUID{two.ID, three.ID}) {
		t.Errorf("newer than the first, oldest first: %v", got)
	}
}

// readBoundHistory: the bounds of an invocation's grant leave a full page
// of what they read, both ways, in a channel's list and in a thread.
func readBoundHistory(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	root := post(t, s, c.ID, ada, uuid.UUID{}, 2)
	one, two := post(t, s, c.ID, ada, root.ID, 3), post(t, s, c.ID, ada, root.ID, 4)
	middle := post(t, s, c.ID, ada, uuid.UUID{}, 5)
	three := post(t, s, c.ID, ada, root.ID, 6)
	last := post(t, s, c.ID, ada, uuid.UUID{}, 7)
	for name, w := range map[string]struct {
		within           chat.ReadBounds
		channel, replies []uuid.UUID // newest first
	}{
		"none":           {},
		"one message":    {within: chat.ReadBounds{Messages: []uuid.UUID{middle.ID, two.ID}}, channel: []uuid.UUID{middle.ID}, replies: []uuid.UUID{two.ID}},
		"up to a reply":  {within: chat.ReadBounds{UpTo: two.ID}, channel: []uuid.UUID{root.ID}, replies: []uuid.UUID{two.ID, one.ID}},
		"up to the last": {within: chat.ReadBounds{UpTo: last.ID}, channel: []uuid.UUID{last.ID, middle.ID, root.ID}, replies: []uuid.UUID{three.ID, two.ID, one.ID}},
		"a thread to it": {
			within:  chat.ReadBounds{Messages: []uuid.UUID{last.ID}, Threads: []chat.ThreadBound{{Root: root.ID, UpTo: two.ID}}},
			channel: []uuid.UUID{last.ID, root.ID}, replies: []uuid.UUID{two.ID, one.ID},
		},
	} {
		for list, l := range map[string]struct {
			want         []uuid.UUID
			older, newer []chat.Message
		}{
			"the channel": {
				w.channel, must(s.MessagesOfChannel(ctx, c.ID, uuid.Max(), 2, &w.within))(t),
				must(s.MessagesOfChannelAfter(ctx, c.ID, uuid.UUID{}, 2, &w.within))(t),
			},
			"the thread": {w.replies, must(s.RepliesOf(ctx, root.ID, uuid.Max(), 2, &w.within))(t), must(s.RepliesOfAfter(ctx, root.ID, uuid.UUID{}, 2, &w.within))(t)},
		} {
			n := min(2, len(l.want))
			oldest := slices.Clone(l.want[len(l.want)-n:])
			slices.Reverse(oldest)
			if got := messageIDs(l.older); !slices.Equal(got, l.want[:n]) {
				t.Errorf("%s: %s newest first: %v, want %v", name, list, got, l.want[:n])
			}
			if got := messageIDs(l.newer); !slices.Equal(got, oldest) {
				t.Errorf("%s: %s oldest first: %v, want %v", name, list, got, oldest)
			}
		}
	}
}

// importingCases are what an importing.Store finds of the messages an
// import brought.
var importingCases = cases{
	{"the imported messages around a position are found", importedAround},
}

func importedAround(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c, other := channel(t, s, chat.KindPublic, "general", ada, 1), channel(t, s, chat.KindPublic, "other", ada, 1)
	imported := func(channelID uuid.UUID, minute int) chat.Message {
		t.Helper()
		m := chat.Message{ID: uuid.NewV7(), ChannelID: channelID, AuthorID: ada, CreatedAt: at(minute), Imported: true}
		if err := s.InsertMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	first, second := imported(c.ID, 2), imported(c.ID, 3)
	gone, written, last := post(t, s, c.ID, ada, uuid.UUID{}, 4), post(t, s, c.ID, ada, uuid.UUID{}, 5), post(t, s, c.ID, ada, uuid.UUID{}, 6)
	imported(other.ID, 7)
	if err := s.MarkDeleted(ctx, gone.ID, at(8)); err != nil {
		t.Fatal(err)
	}
	if id, ok := mustTwo(s.NewestImportedBefore(ctx, c.ID, last.ID))(t); !ok || id != second.ID {
		t.Errorf("the newest imported before the last: %v, %v", id, ok)
	}
	if id, ok := mustTwo(s.NewestImportedBefore(ctx, c.ID, second.ID))(t); !ok || id != first.ID {
		t.Errorf("the newest imported before the second: %v, %v", id, ok)
	}
	if _, ok := mustTwo(s.NewestImportedBefore(ctx, c.ID, first.ID))(t); ok {
		t.Error("an imported one before the first")
	}
	if id, ok := mustTwo(s.FirstNotImportedAfter(ctx, c.ID, first.ID))(t); !ok || id != written.ID {
		t.Errorf("the first not imported after the first, the deleted one aside: %v, %v", id, ok)
	}
	if _, ok := mustTwo(s.FirstNotImportedAfter(ctx, c.ID, last.ID))(t); ok {
		t.Error("one not imported after the last")
	}
}
