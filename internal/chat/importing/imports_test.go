// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package importing_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/importing"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

func importedFile(content string) importing.ImportedFile {
	return importing.ImportedFile{ID: uuid.NewV7(), Name: "notes.txt", ContentType: "text/plain; charset=utf-8", Size: int64(len(content)),
		Open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader([]byte(content))), nil }}
}

func TestAnImportedChannelIsMadeOnceAndGetsAFreeName(t *testing.T) {
	h := newHarness(t)
	admin, adminID := h.Person(identity.RoleAdmin)
	h.Channel(admin, "general", chat.KindPublic)
	in := importing.ImportedChannel{ID: uuid.NewV7(), Name: "General", Topic: "Hello", CreatedBy: adminID, CreatedAt: h.Now}
	created, err := h.service.ImportChannel(t.Context(), in)
	if err != nil || !created {
		t.Fatalf("import: %v %v", created, err)
	}
	c, err := h.service.Channel(admin, in.ID)
	if err != nil || c.Name != "general-2" || c.Topic != "Hello" {
		t.Fatalf("channel %+v, %v", c.Channel, err)
	}
	if again, err := h.service.ImportChannel(t.Context(), in); err != nil || again {
		t.Errorf("a second import made it again: %v %v", again, err)
	}
}

func TestAnImportedMessageKeepsItsAuthorTimeAndThreadAndIsMadeOnce(t *testing.T) {
	h := newHarness(t)
	admin, adminID := h.Person(identity.RoleAdmin)
	_, author := h.Member()
	_, reader := h.Member()
	in := importing.ImportedChannel{ID: uuid.NewV7(), Name: "town", CreatedBy: adminID, CreatedAt: h.Now}
	if _, err := h.service.ImportChannel(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	_, err := h.service.ImportMembers(t.Context(), in.ID, []importing.ImportedMember{{UserID: author, Owner: true}, {UserID: reader}, {UserID: adminID}}, h.Now)
	if err != nil {
		t.Fatal(err)
	}
	at := h.Now.Add(-48 * time.Hour)
	edited := at.Add(time.Minute)
	root := importing.ImportedMessage{ID: uuid.NewV7(), ChannelID: in.ID, AuthorID: author, CreatedAt: at, EditedAt: &edited, Markdown: "the plan",
		Files: []importing.ImportedFile{importedFile("hello")}, Reactions: []importing.ImportedReaction{{UserID: reader, Emoji: "👍", At: at}},
		Pinned: true, SavedBy: []uuid.UUID{reader}}
	res, err := h.service.ImportMessage(t.Context(), root)
	if err != nil || !res.Created || res.Files != 1 || res.Reactions != 1 || res.Pins != 1 || res.Saved != 1 {
		t.Fatalf("import: %+v, %v", res, err)
	}
	reply := importing.ImportedMessage{
		ID: uuid.NewV7(), ChannelID: in.ID, ThreadRootID: root.ID, AuthorID: reader, CreatedAt: at.Add(time.Hour), Markdown: "agreed",
	}
	if _, err := h.service.ImportMessage(t.Context(), reply); err != nil {
		t.Fatal(err)
	}
	if again, err := h.service.ImportMessage(t.Context(), root); err != nil || again.Created {
		t.Errorf("a second import made it again: %+v %v", again, err)
	}
	if err := h.service.FinishImport(t.Context(), []uuid.UUID{in.ID}); err != nil {
		t.Fatal(err)
	}
	page, err := h.History.Messages(admin, in.ID, uuid.UUID{}, 10)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("messages: %+v, %v", page, err)
	}
	m := page.Items[0]
	if !m.Imported || m.AuthorID != author || !m.CreatedAt.Equal(at) || m.EditedAt == nil || m.Markdown != "the plan" || len(m.Attachments) != 1 {
		t.Errorf("the imported message: %+v", m)
	}
	if m.Thread.Replies != 1 {
		t.Errorf("its thread: %+v", m.Thread)
	}
	c, err := h.service.Channel(admin, in.ID)
	if err != nil || c.Unread {
		t.Errorf("imported history counts as unread: %+v, %v", c, err)
	}
}

func TestEmojiAreFoundByTheirShortCodeAndUnicodeName(t *testing.T) {
	for name, want := range map[string]string{
		"+1": "👍", ":tada:": "🎉", "thumbs_up": "👍", "red_heart": "❤️", "heart": "❤️",
		"flag_germany": "🇩🇪", "joy_cat": "😹", "thinking": "🤔", "rofl": "🤣",
	} {
		if got, ok := reactions.EmojiNamed(name); !ok || got != want {
			t.Errorf("%s: %q %v", name, got, ok)
		}
	}
	if _, ok := reactions.EmojiNamed("partyparrot"); ok {
		t.Error("a custom emoji was found")
	}
}

// idAt is a UUIDv7 of the time t.
func idAt(t time.Time) uuid.UUID {
	id := uuid.NewV7()
	binary.BigEndian.PutUint16(id[4:6], uint16(t.UnixMilli()))
	binary.BigEndian.PutUint32(id[0:4], uint32(t.UnixMilli()>>16))
	return id
}

func TestFinishingAnImportMovesNoReadPositionPastNow(t *testing.T) {
	h := newHarness(t)
	_, author := h.Member()
	_, readerID := h.Member()
	in := importing.ImportedChannel{ID: uuid.NewV7(), Name: "town", CreatedBy: author, CreatedAt: h.Now}
	if _, err := h.service.ImportChannel(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.ImportMembers(t.Context(), in.ID, []importing.ImportedMember{{UserID: author}, {UserID: readerID}}, h.Now); err != nil {
		t.Fatal(err)
	}
	past := idAt(h.Now.Add(-time.Hour))
	for _, id := range []uuid.UUID{past, idAt(h.Now.Add(time.Hour))} {
		at := time.UnixMilli(int64(binary.BigEndian.Uint64(id[:8]) >> 16)).UTC()
		m := importing.ImportedMessage{ID: id, ChannelID: in.ID, AuthorID: author, CreatedAt: at, Markdown: "at " + at.String()}
		if _, err := h.service.ImportMessage(t.Context(), m); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.service.FinishImport(t.Context(), []uuid.UUID{in.ID}); err != nil {
		t.Fatal(err)
	}
	if got := h.Store.ReadPosition(in.ID, readerID); got != past {
		t.Errorf("read position %v, want %v", got, past)
	}
}

func TestFinishingAnImportLeavesAMessageNoImportBroughtUnread(t *testing.T) {
	h := newHarness(t)
	_, authorID := h.Member()
	_, readerID := h.Member()
	in := importing.ImportedChannel{ID: uuid.NewV7(), Name: "town", CreatedBy: authorID, CreatedAt: h.Now}
	if _, err := h.service.ImportChannel(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.ImportMembers(t.Context(), in.ID, []importing.ImportedMember{{UserID: authorID}, {UserID: readerID}}, h.Now); err != nil {
		t.Fatal(err)
	}
	older := idAt(h.Now.Add(-2 * time.Hour))
	_, err := h.service.ImportMessage(t.Context(), importing.ImportedMessage{
		ID: older, ChannelID: in.ID, AuthorID: authorID, CreatedAt: h.Now.Add(-2 * time.Hour), Markdown: "older",
	})
	if err != nil {
		t.Fatal(err)
	}
	written := chat.Message{ID: idAt(h.Now.Add(-90 * time.Minute)), ChannelID: in.ID, AuthorID: authorID, CreatedAt: h.Now.Add(-90 * time.Minute)}
	if err := h.Store.InsertMessage(t.Context(), written); err != nil {
		t.Fatal(err)
	}
	later := h.Now.Add(-time.Hour)
	_, err = h.service.ImportMessage(t.Context(), importing.ImportedMessage{
		ID: idAt(later), ChannelID: in.ID, AuthorID: authorID, CreatedAt: later, Markdown: "later",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.service.FinishImport(t.Context(), []uuid.UUID{in.ID}); err != nil {
		t.Fatal(err)
	}
	if got := h.Store.ReadPosition(in.ID, readerID); got != older {
		t.Errorf("read position %v, want %v before %v", got, older, written.ID)
	}
}

func TestTwoPostsOfAnAuthorInOneMillisecondAreNotMerged(t *testing.T) {
	h := newHarness(t)
	_, author := h.Member()
	in := importing.ImportedChannel{ID: uuid.NewV7(), Name: "town", CreatedBy: author, CreatedAt: h.Now}
	if _, err := h.service.ImportChannel(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	m := importing.ImportedMessage{ID: uuid.NewV7(), ChannelID: in.ID, AuthorID: author, CreatedAt: h.Now, Markdown: "first"}
	if _, err := h.service.ImportMessage(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	if res, err := h.service.ImportMessage(t.Context(), m); err != nil || res.Created {
		t.Errorf("the same post again: %+v %v", res, err)
	}
	m.Markdown = "second"
	if _, err := h.service.ImportMessage(t.Context(), m); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("another post under its id: %v", err)
	}
}
