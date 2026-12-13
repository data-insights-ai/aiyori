// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/scheduledmessagestest"
)

// uploadMaxAge is how long the purge leaves an upload no message holds.
const uploadMaxAge = 24 * time.Hour

func upload(t *testing.T, h *scheduledmessagestest.Harness, ctx context.Context, channelID uuid.UUID, name string) chat.Attachment {
	t.Helper()
	a, err := h.Parts.Upload(ctx, channelID, chat.Upload{Name: name, Body: strings.NewReader(name)})
	if err != nil {
		t.Fatalf("upload %s: %v", name, err)
	}
	return a
}

// purge runs chat's purge of uploads at the harness's time.
func purge(t *testing.T, h *scheduledmessagestest.Harness) {
	t.Helper()
	if _, err := h.Parts.PurgeAttachments(t.Context(), uploadMaxAge); err != nil {
		t.Fatalf("purge: %v", err)
	}
}

// filesOf is the posts of a channel with their files.
func filesOf(t *testing.T, h *scheduledmessagestest.Harness, ctx context.Context, channelID uuid.UUID) []chat.MessageView {
	t.Helper()
	page, err := h.Parts.Messages(ctx, channelID, uuid.UUID{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	return page.Items
}

// A file outlives the purge of uploads until its message is sent two
// days later, and is posted with it.
func TestAScheduledMessageKeepsAndPostsItsFiles(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, _ := h.Person()
	c := h.Channel(ada, "general")
	a := upload(t, h, ada, c.ID, "plan.txt")
	m, err := h.Service.Schedule(ada, scheduledmessages.NewScheduled{
		ChannelID: c.ID, Markdown: "the plan", AttachmentIDs: []uuid.UUID{a.ID}, SendAt: h.Now.Add(48 * time.Hour),
	})
	if err != nil || len(m.AttachmentIDs) != 1 {
		t.Fatalf("schedule: %+v, %v", m, err)
	}
	h.Now = h.Now.Add(47 * time.Hour)
	purge(t, h)
	h.Now = h.Now.Add(time.Hour)
	if n := h.Run(); n != 1 {
		t.Fatalf("handled %d", n)
	}
	posted := filesOf(t, h, ada, c.ID)
	if len(posted) != 1 || len(posted[0].Attachments) != 1 || posted[0].Attachments[0].ID != a.ID {
		t.Fatalf("posted: %+v", posted)
	}
}

// Only the caller's free uploads to the channel go with a message.
func TestAScheduledMessageTakesOnlyTheCallersFreeUploads(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, _ := h.Person()
	bob, bobID := h.Person()
	c := h.Channel(ada, "general")
	other := h.Channel(ada, "other")
	h.Join(ada, c.ID, bobID)
	mine := upload(t, h, ada, c.ID, "a.txt")
	elsewhere := upload(t, h, ada, other.ID, "b.txt")
	for name, try := range map[string]struct {
		who context.Context
		ids []uuid.UUID
	}{
		"someone else's":  {bob, []uuid.UUID{mine.ID}},
		"unknown":         {ada, []uuid.UUID{uuid.NewV7()}},
		"twice":           {ada, []uuid.UUID{mine.ID, mine.ID}},
		"another channel": {ada, []uuid.UUID{elsewhere.ID}},
	} {
		_, err := h.Service.Schedule(try.who, scheduledmessages.NewScheduled{
			ChannelID: c.ID, Markdown: "x", AttachmentIDs: try.ids, SendAt: h.Now.Add(time.Hour),
		})
		if !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A file deleted before the time fails the message as files_unavailable,
// and its text is kept.
func TestAScheduledMessageWhoseFileIsGoneFails(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, _ := h.Person()
	c := h.Channel(ada, "general")
	a := upload(t, h, ada, c.ID, "plan.txt")
	m, err := h.Service.Schedule(ada, scheduledmessages.NewScheduled{
		ChannelID: c.ID, Markdown: "the plan", AttachmentIDs: []uuid.UUID{a.ID}, SendAt: h.Now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Parts.Discard(ada, a.ID); err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(time.Hour)
	h.Run()
	got, err := h.Service.ScheduledMessage(ada, m.ID)
	if err != nil || got.State != scheduledmessages.StateFailed || got.Failure != scheduledmessages.FailureFilesUnavailable {
		t.Fatalf("after the send: %+v, %v", got, err)
	}
	if len(h.Messages(ada, c.ID)) != 0 {
		t.Error("posted without its file")
	}
}

// A later time keeps the files until then.
func TestALaterTimeKeepsTheFilesLonger(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, _ := h.Person()
	c := h.Channel(ada, "general")
	a := upload(t, h, ada, c.ID, "plan.txt")
	m, err := h.Service.Schedule(ada, scheduledmessages.NewScheduled{
		ChannelID: c.ID, Markdown: "the plan", AttachmentIDs: []uuid.UUID{a.ID}, SendAt: h.Now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	later := h.Now.Add(72 * time.Hour)
	if _, err := h.Service.UpdateScheduled(ada, m.ID, scheduledmessages.ScheduledChange{SendAt: &later}); err != nil {
		t.Fatal(err)
	}
	h.Now = later.Add(-time.Minute)
	purge(t, h)
	h.Now = later
	h.Run()
	if posted := filesOf(t, h, ada, c.ID); len(posted) != 1 || len(posted[0].Attachments) != 1 {
		t.Fatalf("posted: %+v", posted)
	}
}

// gone reports whether chat's purge removed the upload.
func gone(t *testing.T, h *scheduledmessagestest.Harness, ctx context.Context, id uuid.UUID) bool {
	t.Helper()
	_, _, err := h.Parts.Download(ctx, id)
	return errors.Is(err, chat.ErrNotFound)
}

// A canceled message gives its file back to the purge, which removes it
// a day after its upload.
func TestACanceledMessageReleasesItsFiles(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, _ := h.Person()
	c := h.Channel(ada, "general")
	a := upload(t, h, ada, c.ID, "plan.txt")
	m, err := h.Service.Schedule(ada, scheduledmessages.NewScheduled{
		ChannelID: c.ID, Markdown: "the plan", AttachmentIDs: []uuid.UUID{a.ID}, SendAt: h.Now.Add(72 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Service.CancelScheduled(ada, m.ID); err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(uploadMaxAge + time.Hour)
	purge(t, h)
	if !gone(t, h, ada, a.ID) {
		t.Error("the file of a canceled message is kept")
	}
}

// A message the store refuses (too many scheduled) keeps no file, but one
// another message holds stays kept for it.
func TestARefusedMessageReleasesItsFiles(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, _ := h.Person()
	c := h.Channel(ada, "general")
	held := upload(t, h, ada, c.ID, "held.txt")
	loose := upload(t, h, ada, c.ID, "loose.txt")
	later := h.Now.Add(72 * time.Hour)
	if _, err := h.Service.Schedule(ada, scheduledmessages.NewScheduled{
		ChannelID: c.ID, Markdown: "held", AttachmentIDs: []uuid.UUID{held.ID}, SendAt: later,
	}); err != nil {
		t.Fatal(err)
	}
	for range scheduledmessages.MaxScheduled - 1 {
		h.Schedule(ada, c.ID, "text", 72*time.Hour)
	}
	_, err := h.Service.Schedule(ada, scheduledmessages.NewScheduled{
		ChannelID: c.ID, Markdown: "one too many", AttachmentIDs: []uuid.UUID{held.ID, loose.ID}, SendAt: later,
	})
	if !errors.Is(err, scheduledmessages.ErrConflict) {
		t.Fatalf("over the limit: %v", err)
	}
	h.Now = h.Now.Add(uploadMaxAge + time.Hour)
	purge(t, h)
	if !gone(t, h, ada, loose.ID) || gone(t, h, ada, held.ID) {
		t.Errorf("after the purge: loose gone %v, held gone %v", gone(t, h, ada, loose.ID), gone(t, h, ada, held.ID))
	}
}

// A new time for a message whose file is gone drops that file and sends
// the text with the files left.
func TestANewTimeDropsTheFilesThatAreGone(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, _ := h.Person()
	c := h.Channel(ada, "general")
	kept := upload(t, h, ada, c.ID, "kept.txt")
	deleted := upload(t, h, ada, c.ID, "deleted.txt")
	m, err := h.Service.Schedule(ada, scheduledmessages.NewScheduled{
		ChannelID: c.ID, Markdown: "the plan", AttachmentIDs: []uuid.UUID{kept.ID, deleted.ID}, SendAt: h.Now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Parts.Discard(ada, deleted.ID); err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(time.Hour)
	h.Run()
	later := h.Now.Add(time.Hour)
	again, err := h.Service.UpdateScheduled(ada, m.ID, scheduledmessages.ScheduledChange{SendAt: &later})
	if err != nil || len(again.AttachmentIDs) != 1 || again.AttachmentIDs[0] != kept.ID {
		t.Fatalf("scheduled again: %+v, %v", again, err)
	}
	h.Now = later
	h.Run()
	if posted := filesOf(t, h, ada, c.ID); len(posted) != 1 || len(posted[0].Attachments) != 1 || posted[0].Markdown != "the plan" {
		t.Fatalf("posted: %+v", posted)
	}
}
