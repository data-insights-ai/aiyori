// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/organizing"
	"github.com/data-insights-ai/aiyori/internal/chat/relayed"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// granted is a private channel of a member with what was posted before
// and after a message asked an agent that is no member, which reads the
// whole conversation by its invocation's grant: a pinned message, a file
// and a relayed message on each side.
type granted struct {
	s                         *chattest.Stack
	member, agent             context.Context
	channel                   uuid.UUID
	pinBefore, pinAfter       uuid.UUID
	fileBefore, fileAfter     chat.Attachment
	originBefore, originAfter uuid.UUID
	pins                      *organizing.Service
}

func grantedConversation(t *testing.T) granted {
	t.Helper()
	s := chattest.NewStack(t)
	member, _ := s.Member()
	g := granted{s: s, member: member, channel: s.Channel(member, "plans", chat.KindPrivate).ID, pins: organizing.New(s.Service, s.Store)}
	g.pinBefore, g.fileBefore, g.originBefore = g.side(t)
	asked := s.Post(member, g.channel, "please look")
	g.pinAfter, g.fileAfter, g.originAfter = g.side(t)
	agent := uuid.NewV7()
	s.Accounts[agent] = true
	s.Invocations.Opened(chat.Invocation{
		ID: uuid.NewV7(), AgentID: agent, ChannelID: g.channel, MessageID: asked.ID, ReplyID: uuid.NewV7(),
		Grant: chat.Grant{Reach: chat.ReachConversation, Documents: true},
	})
	g.agent = identity.WithPrincipal(t.Context(), identity.Principal{UserID: agent, Role: identity.RoleMember, SessionID: uuid.NewV7()})
	return g
}

// side posts a pinned message, a message with a file and a relayed
// message, and gives the pinned message, the file and the relayed origin.
func (g granted) side(t *testing.T) (uuid.UUID, chat.Attachment, uuid.UUID) {
	t.Helper()
	pinned := g.s.Post(g.member, g.channel, "pinned")
	if err := g.pins.Pin(g.member, pinned.ID); err != nil {
		t.Fatal(err)
	}
	file := g.s.Upload(g.member, g.channel, "notes.txt", "notes")
	if _, err := g.s.Messages.Post(g.member, g.channel, chat.NewMessage{Markdown: "a file", AttachmentIDs: []uuid.UUID{file.ID}}); err != nil {
		t.Fatal(err)
	}
	origin := chat.Origin{ID: uuid.NewV7(), AuthorID: uuid.NewV7(), AuthorName: "Grace"}
	if _, err := g.s.Messages.Post(g.member, g.channel, chat.NewMessage{Markdown: "from outside", Origin: origin}); err != nil {
		t.Fatal(err)
	}
	return pinned.ID, file, origin.ID
}

// An agent reads nothing after the message that asked it, by any path:
// its pins list holds the earlier pin only.
func TestAGrantReadsNoPinAfterTheAskingMessage(t *testing.T) {
	g := grantedConversation(t)
	pins, err := g.pins.Pins(g.agent, g.channel)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]uuid.UUID, len(pins))
	for i, p := range pins {
		ids[i] = p.Message.ID
	}
	if !slices.Equal(ids, []uuid.UUID{g.pinBefore}) {
		t.Errorf("pins %v, want only %v", ids, g.pinBefore)
	}
}

// Its list of files holds the earlier file only.
func TestAGrantReadsNoFileAfterTheAskingMessage(t *testing.T) {
	g := grantedConversation(t)
	page, err := g.s.Files.Files(g.agent, g.channel, files.FileQuery{})
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]uuid.UUID, len(page.Items))
	for i, f := range page.Items {
		ids[i] = f.ID
	}
	if !slices.Equal(ids, []uuid.UUID{g.fileBefore.ID}) {
		t.Errorf("files %v, want only %v", ids, g.fileBefore.ID)
	}
}

// A page of one file is the earlier file, full, and ends there: its
// cursor never comes from a file the grant does not read, so it tells
// nothing of the later file's name, size or id.
func TestAGrantsPageOfFilesCarriesNoLaterFileInItsCursor(t *testing.T) {
	g := grantedConversation(t)
	page, err := g.s.Files.Files(g.agent, g.channel, files.FileQuery{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != g.fileBefore.ID {
		t.Errorf("page %+v, want the earlier file", page.Items)
	}
	if page.Next == "" {
		return
	}
	parts, err := chat.DecodeKey(page.Next, 4)
	if err != nil || parts[3] == g.fileAfter.ID.String() || parts[1] == g.fileAfter.Name && parts[3] != g.fileBefore.ID.String() {
		t.Errorf("the cursor %v (%v) tells of the later file", parts, err)
	}
}

// Many files it does not read cost one query: the store leaves them out,
// so a page is never refilled behind them.
func TestManyFilesAGrantDoesNotReadCostOneQuery(t *testing.T) {
	g := grantedConversation(t)
	for range 5 {
		g.side(t)
	}
	before := g.s.Store.FileQueries()
	page, err := g.s.Files.Files(g.agent, g.channel, files.FileQuery{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if n := g.s.Store.FileQueries() - before; n != 1 {
		t.Errorf("%d queries for a page", n)
	}
	if len(page.Items) != 1 || page.Items[0].ID != g.fileBefore.ID || page.Next != "" {
		t.Errorf("page %+v, next %q: want the earlier file alone", page.Items, page.Next)
	}
}

// It downloads the earlier file, never the later one.
func TestAGrantDownloadsNoAttachmentAfterTheAskingMessage(t *testing.T) {
	g := grantedConversation(t)
	_, body, err := g.s.Files.Download(g.agent, g.fileBefore.ID)
	if err != nil {
		t.Fatalf("the earlier file: %v", err)
	}
	_ = body.Close()
	_, _, err = g.s.Files.Download(g.agent, g.fileAfter.ID)
	if !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the later file: %v", err)
	}
}

// It finds the earlier relayed message by its origin, never the later.
func TestAGrantReadsNoRelayedMessageAfterTheAskingMessage(t *testing.T) {
	g := grantedConversation(t)
	origins := relayed.New(g.s.Service, g.s.Store)
	if _, err := origins.MessageByOrigin(g.agent, g.channel, g.originBefore); err != nil {
		t.Errorf("the earlier one: %v", err)
	}
	_, err := origins.MessageByOrigin(g.agent, g.channel, g.originAfter)
	if !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the later one: %v", err)
	}
}
