// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records_test

import (
	"errors"
	"io"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// A hold on a custodian keeps what they wrote anywhere and every message
// of their direct conversations, within its time range; retention and a
// deletion leave it, the chat shows the deletion, and the export has every
// version and file. Released, the next sweep and purge remove it all.
func TestAHoldKeepsACustodiansMessagesThroughRetentionAndDeletion(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	general := h.Channel(bob, "general", chat.KindPublic)
	if _, err := h.Channels.Join(ada, general.ID); err != nil {
		t.Fatal(err)
	}
	direct, err := h.Channels.OpenDirect(bob, []uuid.UUID{adaID})
	if err != nil {
		t.Fatal(err)
	}
	before := h.Post(ada, general.ID, "before the range")
	h.Now = h.Now.Add(time.Hour)
	from := h.Now
	file := h.Upload(ada, general.ID, "contract.txt", "the terms")
	says, err := h.Messages.Post(ada, general.ID, chat.NewMessage{Markdown: "first words", AttachmentIDs: []uuid.UUID{file.ID}})
	if err != nil {
		t.Fatal(err)
	}
	edited := "second words"
	if _, err := h.Messages.Edit(ada, says.ID, &edited); err != nil {
		t.Fatal(err)
	}
	toAda := h.Post(bob, direct.ID, "to ada")
	other := h.Post(bob, general.ID, "bob alone")
	h.Holds.Now = chat.Held{{ID: uuid.NewV7(), Custodians: []uuid.UUID{adaID}, From: from}}

	if err := h.Messages.Delete(ada, says.ID); err != nil {
		t.Fatal(err)
	}
	if v, err := h.History.History(ada, says.ID); err == nil && len(v) > 0 {
		t.Errorf("a deleted held message still shows its versions: %v", v)
	}
	h.Now = h.Now.Add(48 * time.Hour)
	removed, err := h.service.ExpireMessages(t.Context(), records.Expiry{Before: h.Now})
	// Retention takes system messages as any other: the line that Bob joined goes too.
	if err != nil || removed != 3 {
		t.Fatalf("ExpireMessages = %d, %v; want the message before the range, bob's own and his joining", removed, err)
	}
	for _, gone := range []uuid.UUID{before.ID, other.ID} {
		if _, err := h.History.History(bob, gone); !errors.Is(err, chat.ErrNotFound) {
			t.Errorf("a message no hold covers stayed: %v", err)
		}
	}
	if n, err := h.Files.PurgeAttachments(t.Context(), 24*time.Hour); err != nil || n != 0 {
		t.Errorf("the purge removed %d held files, %v", n, err)
	}

	checkHeldExport(t, h, []uuid.UUID{says.ID, toAda.ID}, adaID, edited)
	ids, err := h.service.HeldConversations(t.Context(), h.Holds.Now[0])
	if err != nil || len(ids) != 2 || !slices.Contains(ids, general.ID) || !slices.Contains(ids, direct.ID) {
		t.Errorf("conversations %v, %v", ids, err)
	}
	checkRelease(t, h, adaID, bobID)
}

// checkHeldExport checks that the export has the messages want, the first
// deleted by author with both versions, its file.
func checkHeldExport(t *testing.T, h *harness, want []uuid.UUID, author uuid.UUID, edited string) {
	t.Helper()
	exported := heldExport(t, h, h.Holds.Now[0])
	if got := slices.Collect(func(yield func(uuid.UUID) bool) {
		for _, m := range exported {
			yield(m.ID)
		}
	}); !slices.Equal(got, want) {
		t.Fatalf("export %v, want ada's message and her direct conversation's", got)
	}
	kept := exported[0]
	if kept.Deletion == nil || kept.Deletion.By != author || len(kept.Versions) != 2 || kept.Versions[1].Markdown != edited || len(kept.Attachments) != 1 {
		t.Fatalf("kept message %+v, want its deletion, both versions and its file", kept)
	}
	r, err := h.service.OpenHeldFile(t.Context(), kept.Attachments[0])
	if err != nil {
		t.Fatal(err)
	}
	if body, _ := io.ReadAll(r); string(body) != "the terms" {
		t.Errorf("held file %q", body)
	}
	_ = r.Close()
}

// checkRelease counts what the hold keeps of ada and bob, then releases
// the holds: the purge and the next sweep take what they kept.
func checkRelease(t *testing.T, h *harness, adaID, bobID uuid.UUID) {
	t.Helper()
	if counts, err := h.service.HeldOf(t.Context(), adaID, h.Holds.Now); err != nil || counts != (records.HeldCounts{Messages: 1, Files: 1}) {
		t.Errorf("HeldOf = %+v, %v", counts, err)
	}
	if counts, _ := h.service.HeldOf(t.Context(), bobID, h.Holds.Now); counts.Messages != 1 {
		t.Errorf("bob's message in ada's direct conversation is held: %+v", counts)
	}
	h.Holds.Now = nil
	if n, err := h.service.ReleaseUnheld(t.Context()); err != nil || n != 1 {
		t.Errorf("ReleaseUnheld = %d, %v", n, err)
	}
	if n, err := h.Files.PurgeAttachments(t.Context(), 24*time.Hour); err != nil || n != 1 {
		t.Errorf("after the release the purge removed %d, %v", n, err)
	}
	if removed, err := h.service.ExpireMessages(t.Context(), records.Expiry{Before: h.Now}); err != nil || removed != 2 {
		t.Errorf("after the release ExpireMessages = %d, %v", removed, err)
	}
}

// A reply a hold covers keeps its whole thread from retention.
func TestAHeldReplyKeepsItsThread(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	if _, err := h.Channels.Join(bob, general.ID); err != nil {
		t.Fatal(err)
	}
	root := h.Post(ada, general.ID, "question")
	h.Reply(bob, root, "answer", false)
	h.Holds.Now = chat.Held{{Custodians: []uuid.UUID{bobID}}}
	h.Now = h.Now.Add(time.Hour)
	if removed, err := h.service.ExpireMessages(t.Context(), records.Expiry{Before: h.Now}); err != nil || removed != 0 {
		t.Errorf("ExpireMessages = %d, %v; the held reply's thread stays", removed, err)
	}
}

// A hold's time range is half open: To itself is outside.
func TestAHoldsRangeEndsBeforeTo(t *testing.T) {
	at := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	channel := uuid.NewV7()
	m := chat.Message{ChannelID: channel, CreatedAt: at}
	hold := chat.Hold{Channels: []uuid.UUID{channel}, From: at.Add(-time.Hour), To: at}
	if hold.Covers(m, chat.Channel{}, nil) {
		t.Error("a message at To is held")
	}
	hold.To = at.Add(time.Nanosecond)
	if !hold.Covers(m, chat.Channel{}, nil) {
		t.Error("a message before To is not held")
	}
}

func heldExport(t *testing.T, h *harness, hold chat.Hold) []records.HeldMessage {
	t.Helper()
	var out []records.HeldMessage
	for m, err := range h.service.HeldMessages(t.Context(), hold, uuid.UUID{}, uuid.UUID{}) {
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

// HeldAmong names the messages the holds in force keep, for the modules
// that derive records from them.
func TestHeldAmongNamesTheMessagesAHoldKeeps(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	held := h.Channel(ada, "held", chat.KindPublic)
	free := h.Channel(ada, "free", chat.KindPublic)
	in, out := h.Post(ada, held.ID, "kept"), h.Post(ada, free.ID, "not kept")
	ids := []uuid.UUID{in.ID, out.ID}
	if got, err := h.service.HeldAmong(t.Context(), ids); err != nil || len(got) != 0 {
		t.Errorf("without a hold: %v, %v", got, err)
	}
	h.Holds.Now = chat.Held{{Channels: []uuid.UUID{held.ID}}}
	if got, err := h.service.HeldAmong(t.Context(), ids); err != nil || !slices.Equal(got, []uuid.UUID{in.ID}) {
		t.Errorf("HeldAmong = %v, %v", got, err)
	}
}

// A hold's channel picker finds public and private channels by the start
// of their name, never a direct conversation, and reads them by id.
func TestAHoldsPickerFindsChannelsByName(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	open := h.Channel(ada, "legal-open", chat.KindPublic)
	closed := h.Channel(ada, "Legal-closed", chat.KindPrivate)
	h.Channel(ada, "general", chat.KindPublic)
	found, err := h.service.ChannelsNamed(t.Context(), "legal", 10)
	if err != nil || len(found) != 2 || found[0].ID != closed.ID || found[1].ID != open.ID {
		t.Fatalf("found %+v, %v", found, err)
	}
	byID, err := h.service.ChannelsByID(t.Context(), []uuid.UUID{open.ID, uuid.NewV7()})
	if err != nil || len(byID) != 1 || byID[0].ID != open.ID {
		t.Errorf("by id %+v, %v", byID, err)
	}
}

// HeldScope names the channels the holds keep, a custodian's direct
// conversations among them, and the custodians, for modules that keep
// things by conversation and person; empty lists without a hold.
func TestHeldScopeNamesHeldChannelsAndCustodians(t *testing.T) {
	h := newHarness(t)
	_, adaID := h.Member()
	bob, _ := h.Member()
	held := h.Channel(bob, "held", chat.KindPublic)
	h.Channel(bob, "free", chat.KindPublic)
	direct, err := h.Channels.OpenDirect(bob, []uuid.UUID{adaID})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := h.service.HeldScope(t.Context()); err != nil || got.Channels == nil || got.Custodians == nil || len(got.Channels)+len(got.Custodians) != 0 {
		t.Errorf("without a hold: %+v, %v", got, err)
	}
	h.Holds.Now = chat.Held{{Channels: []uuid.UUID{held.ID}}, {Custodians: []uuid.UUID{adaID}}}
	got, err := h.service.HeldScope(t.Context())
	want := []uuid.UUID{held.ID, direct.ID}
	slices.SortFunc(want, uuid.UUID.Compare)
	if err != nil || !slices.Equal(got.Channels, want) || !slices.Equal(got.Custodians, []uuid.UUID{adaID}) {
		t.Errorf("HeldScope = %+v, %v", got, err)
	}
}

// A hold's export carries a message's answers: those in the chat, and
// those of an erased person that only the hold keeps, marked as kept.
func TestAHoldsExportCarriesAnswersAndMarksTheKeptOnes(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	_, bobID := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	m := h.Post(ada, general.ID, "who comes?")
	ctx := t.Context()
	if err := h.Store.InsertInteraction(ctx, chat.Interaction{MessageID: m.ID, UpdatedAt: h.Now, PerPerson: true}); err != nil {
		t.Fatal(err)
	}
	for _, person := range []uuid.UUID{adaID, bobID} {
		if _, err := h.Store.InsertInteractionAnswer(ctx, chat.InteractionAnswer{MessageID: m.ID, UserID: person, Action: "yes", AnsweredAt: h.Now}); err != nil {
			t.Fatal(err)
		}
	}
	hold := chat.Hold{ID: uuid.NewV7(), Channels: []uuid.UUID{general.ID}}
	if err := h.Store.ErasePersonal(ctx, bobID, chat.Held{hold}); err != nil {
		t.Fatal(err)
	}
	got := heldExport(t, h, hold)
	if len(got) != 1 || len(got[0].Answers) != 2 {
		t.Fatalf("export %+v", got)
	}
	for _, a := range got[0].Answers {
		if a.Kept != (a.UserID == bobID) {
			t.Errorf("answer of %v kept = %v", a.UserID, a.Kept)
		}
	}
}
