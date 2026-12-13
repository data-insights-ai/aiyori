// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package importing_test

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/importing"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// An import that runs again completes a message it made: the files and
// reactions it lacked are added once, and its text, stored before the
// import brought mentions over, gets them in place, without an edit
// mark; the mentions are recorded, once.
func TestAnImportAgainCompletesAMessageOnce(t *testing.T) {
	h := newHarness(t)
	admin, adminID := h.Person(identity.RoleAdmin)
	_, author := h.Member()
	_, reader := h.Member()
	in := importing.ImportedChannel{ID: uuid.NewV7(), Name: "town", CreatedBy: adminID, CreatedAt: h.Now}
	if _, err := h.service.ImportChannel(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	_, err := h.service.ImportMembers(t.Context(), in.ID, []importing.ImportedMember{{UserID: author}, {UserID: reader}, {UserID: adminID}}, h.Now)
	if err != nil {
		t.Fatal(err)
	}
	first := importing.ImportedMessage{ID: uuid.NewV7(), ChannelID: in.ID, AuthorID: author, CreatedAt: h.Now.Add(-24 * time.Hour), Markdown: "ask @reader"}
	if res, err := h.service.ImportMessage(t.Context(), first); err != nil || !res.Created {
		t.Fatalf("the first import: %+v %v", res, err)
	}
	again := first
	again.Earlier, again.Markdown = []string{first.Markdown}, "ask <@"+reader.String()+"> <@channel>"
	again.Files = []importing.ImportedFile{importedFile("hello")}
	again.Reactions = []importing.ImportedReaction{{UserID: reader, Emoji: "👍", At: first.CreatedAt}}
	res, err := h.service.ImportMessage(t.Context(), again)
	if err != nil || res != (importing.ImportResult{Files: 1, Reactions: 1}) {
		t.Fatalf("the import again: %+v %v", res, err)
	}
	if res, err := h.service.ImportMessage(t.Context(), again); err != nil || res != (importing.ImportResult{}) {
		t.Errorf("a third import added %+v %v", res, err)
	}
	page, err := h.History.Messages(admin, in.ID, uuid.UUID{}, 10)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("messages: %+v %v", page, err)
	}
	m := page.Items[0]
	if m.Markdown != again.Markdown || m.EditedAt != nil || len(m.Attachments) != 1 || len(m.Reactions) != 1 {
		t.Errorf("the completed message: %+v", m)
	}
	mentioned, err := h.Store.MentionsOfMessage(t.Context(), first.ID)
	if err != nil || !slices.Equal(mentioned, []uuid.UUID{reader}) {
		t.Errorf("mentions %v %v", mentioned, err)
	}
	if b, err := h.Store.BroadcastOf(t.Context(), first.ID); err != nil || b != chat.BroadcastChannel {
		t.Errorf("broadcast %q %v", b, err)
	}
	if n := len(h.Store.Notices()); n != 0 {
		t.Errorf("the import told %d people", n)
	}
	if slices.ContainsFunc(h.Store.Events(), func(e chat.Event) bool { return e.Type == chat.MentionAdded }) {
		t.Error("an imported mention was announced")
	}
}

// An import touches only a message an import made in that conversation
// by that author, never one deleted or edited here since, and never
// brings back one deleted since it made it.
func TestAnImportLeavesWhatPeopleChanged(t *testing.T) {
	h := newHarness(t)
	ada, author := h.Member()
	in := importing.ImportedChannel{ID: uuid.NewV7(), Name: "town", CreatedBy: author, CreatedAt: h.Now}
	if _, err := h.service.ImportChannel(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.ImportMembers(t.Context(), in.ID, []importing.ImportedMember{{UserID: author}}, h.Now); err != nil {
		t.Fatal(err)
	}
	posted := h.Post(ada, in.ID, "written here")
	if _, err := h.service.ImportMessage(t.Context(), importing.ImportedMessage{ID: posted.ID, ChannelID: in.ID, AuthorID: author, CreatedAt: h.Now,
		Markdown: "written here", Files: []importing.ImportedFile{importedFile("x")}}); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a message no import made: %v", err)
	}
	imported := func(text string) importing.ImportedMessage {
		m := importing.ImportedMessage{ID: uuid.NewV7(), ChannelID: in.ID, AuthorID: author, CreatedAt: h.Now.Add(-time.Hour), Markdown: text}
		if _, err := h.service.ImportMessage(t.Context(), m); err != nil {
			t.Fatal(err)
		}
		m.Files, m.Earlier, m.Markdown = []importing.ImportedFile{importedFile("x")}, []string{text}, text+" again"
		return m
	}
	deleted := imported("deleted")
	if err := h.Store.MarkDeleted(t.Context(), deleted.ID, h.Now); err != nil {
		t.Fatal(err)
	}
	edited := imported("edited")
	if err := h.Store.InsertVersion(t.Context(), chat.Version{MessageID: edited.ID, Number: 2, Markdown: "mine", CreatedAt: h.Now}); err != nil {
		t.Fatal(err)
	}
	for _, m := range []importing.ImportedMessage{deleted, edited} {
		if res, err := h.service.ImportMessage(t.Context(), m); err != nil || res != (importing.ImportResult{}) {
			t.Errorf("%s: %+v %v", m.Earlier[0], res, err)
		}
		versions, _ := h.Store.VersionsOfMessage(t.Context(), m.ID)
		if versions[0].Markdown != m.Earlier[0] {
			t.Errorf("%s was rewritten: %+v", m.Earlier[0], versions)
		}
	}
	gone := importing.ImportedMessage{ID: uuid.NewV7(), ChannelID: in.ID, AuthorID: author, CreatedAt: h.Now.Add(-time.Hour), Markdown: "gone", Made: true}
	if res, err := h.service.ImportMessage(t.Context(), gone); err != nil || res != (importing.ImportResult{Gone: true}) {
		t.Errorf("a message deleted since: %+v %v", res, err)
	}
	if _, err := h.Store.MessageByID(t.Context(), gone.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a message deleted since came back: %v", err)
	}
}

// An import again completes the acknowledgements of a message that asks
// for them, once, and leaves a person who unfollowed its thread here so.
func TestAnImportAgainAddsAcknowledgementsAndKeepsAnUnfollow(t *testing.T) {
	h := newHarness(t)
	_, adminID := h.Person(identity.RoleAdmin)
	_, author := h.Member()
	readerCtx, reader := h.Member()
	in := importing.ImportedChannel{ID: uuid.NewV7(), Name: "town", CreatedBy: adminID, CreatedAt: h.Now}
	if _, err := h.service.ImportChannel(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.ImportMembers(t.Context(), in.ID, []importing.ImportedMember{{UserID: author}, {UserID: reader}}, h.Now); err != nil {
		t.Fatal(err)
	}
	root := importing.ImportedMessage{ID: uuid.NewV7(), ChannelID: in.ID, AuthorID: author, CreatedAt: h.Now.Add(-time.Hour), Markdown: "read this",
		Priority: chat.Priority{Level: chat.PriorityImportant, RequestAck: true}}
	if _, err := h.service.ImportMessage(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	if err := h.service.ImportFollowers(t.Context(), root.ID, []uuid.UUID{reader}, root.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.Reading.SetFollowing(readerCtx, root.ID, false); err != nil {
		t.Fatal(err)
	}
	root.Acknowledgements = []importing.ImportedAcknowledgement{{UserID: reader, At: root.CreatedAt}}
	for range 2 {
		if _, err := h.service.ImportMessage(t.Context(), root); err != nil {
			t.Fatal(err)
		}
		if err := h.service.ImportFollowers(t.Context(), root.ID, []uuid.UUID{reader}, root.ID); err != nil {
			t.Fatal(err)
		}
	}
	if acks, err := h.Store.AcknowledgementsOf(t.Context(), []uuid.UUID{root.ID}); err != nil || len(acks[root.ID]) != 1 {
		t.Errorf("acknowledgements %+v %v", acks, err)
	}
	if follows, _ := h.Store.FollowsAmong(t.Context(), reader, []uuid.UUID{root.ID}); follows[root.ID] {
		t.Error("an import again made the reader follow the thread they unfollowed")
	}
}

// Gone names the messages deleted or no more.
func TestGoneNamesDeletedAndMissingMessages(t *testing.T) {
	h := newHarness(t)
	_, adminID := h.Person(identity.RoleAdmin)
	authorCtx, author := h.Member()
	in := importing.ImportedChannel{ID: uuid.NewV7(), Name: "town", CreatedBy: adminID, CreatedAt: h.Now}
	if _, err := h.service.ImportChannel(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.ImportMembers(t.Context(), in.ID, []importing.ImportedMember{{UserID: author}}, h.Now); err != nil {
		t.Fatal(err)
	}
	var ids []uuid.UUID
	for _, text := range []string{"kept", "deleted"} {
		m := importing.ImportedMessage{ID: uuid.NewV7(), ChannelID: in.ID, AuthorID: author, CreatedAt: h.Now.Add(-time.Hour), Markdown: text}
		if _, err := h.service.ImportMessage(t.Context(), m); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.ID)
	}
	if err := h.Messages.Delete(authorCtx, ids[1]); err != nil {
		t.Fatal(err)
	}
	missing := uuid.NewV7()
	gone, err := h.service.Gone(t.Context(), append(ids, missing))
	if err != nil || !slices.Equal(gone, []uuid.UUID{ids[1], missing}) {
		t.Errorf("gone %v %v, want %v", gone, err, []uuid.UUID{ids[1], missing})
	}
}

// A post of files whose text an earlier run stored as blank has no text
// when the import runs again: the import completes it and keeps the
// stored text rather than writing an empty one.
func TestAnImportAgainKeepsTheBlankTextOfAFilePost(t *testing.T) {
	h := newHarness(t)
	_, adminID := h.Person(identity.RoleAdmin)
	in := importing.ImportedChannel{ID: uuid.NewV7(), Name: "files", CreatedBy: adminID, CreatedAt: h.Now}
	if _, err := h.service.ImportChannel(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	first := importing.ImportedMessage{ID: uuid.NewV7(), ChannelID: in.ID, AuthorID: adminID, CreatedAt: h.Now.Add(-time.Hour),
		Markdown: " \n", Files: []importing.ImportedFile{importedFile("scan")}}
	if res, err := h.service.ImportMessage(t.Context(), first); err != nil || !res.Created {
		t.Fatalf("the first import: %+v %v", res, err)
	}
	again := first
	again.Earlier, again.Markdown = []string{first.Markdown, ""}, ""
	if _, err := h.service.ImportMessage(t.Context(), again); err != nil {
		t.Fatalf("the import again: %v", err)
	}
	versions, err := h.Store.VersionsOfMessage(t.Context(), first.ID)
	if err != nil || len(versions) != 1 || versions[0].Markdown != first.Markdown {
		t.Errorf("versions %+v %v", versions, err)
	}
}
