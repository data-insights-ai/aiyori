// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package drafts_test

import (
	"errors"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/draftstest"
)

func TestADraftIsOnePerPlaceAndFollowsItsPerson(t *testing.T) {
	h := draftstest.NewHarness(t)
	ada, adaID := h.Person()
	c := h.Channel(ada, "general")
	root := h.Post(ada, c.ID, "root")
	channel := drafts.Place{ChannelID: c.ID}
	thread := drafts.Place{ChannelID: c.ID, ThreadRootID: root.ID}
	first, kept, err := h.Service.SaveDraft(ada, channel, "hel")
	if err != nil || !kept {
		t.Fatalf("save: %v", err)
	}
	second, _, _ := h.Service.SaveDraft(ada, channel, "hello  ")
	if second.ID != first.ID || second.Markdown != "hello" {
		t.Errorf("the same place keeps one draft: %+v then %+v", first, second)
	}
	if _, _, err := h.Service.SaveDraft(ada, thread, "in the thread"); err != nil {
		t.Fatalf("thread draft: %v", err)
	}
	page, err := h.Service.Drafts(ada, "", 0)
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("drafts: %+v, %v", page.Items, err)
	}
	events := h.EventsOf(drafts.DraftsChanged)
	if len(events) != 3 || events[0].Topic() != chat.UserTopic(adaID) || events[0].ChannelID != c.ID {
		t.Errorf("events: %+v", events)
	}
	if _, kept, err := h.Service.SaveDraft(ada, channel, " \n"); err != nil || kept {
		t.Errorf("an empty text removes the draft: %v", err)
	}
	if page, _ := h.Service.Drafts(ada, "", 0); len(page.Items) != 1 || page.Items[0].ThreadRootID != root.ID {
		t.Errorf("after clearing: %+v", page.Items)
	}
}

func TestADraftNeedsAPlaceOneMayPostTo(t *testing.T) {
	h := draftstest.NewHarness(t)
	ada, _ := h.Person()
	bob, _ := h.Person()
	c := h.Channel(ada, "general")
	if _, _, err := h.Service.SaveDraft(bob, drafts.Place{ChannelID: c.ID}, "hi"); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("not a member: %v", err)
	}
	d, _, _ := h.Service.SaveDraft(ada, drafts.Place{ChannelID: c.ID}, "mine")
	if err := h.Service.DeleteDraft(bob, d.ID); !errors.Is(err, drafts.ErrNotFound) {
		t.Errorf("someone else's draft: %v", err)
	}
	if err := h.Service.DeleteDraft(ada, d.ID); err != nil {
		t.Errorf("delete: %v", err)
	}
}

// A list shows the start of each draft; the composer reads the full text
// of its own place.
func TestAListShowsSnippetsAndAPlaceTheWholeDraft(t *testing.T) {
	h := draftstest.NewHarness(t)
	ada, _ := h.Person()
	c := h.Channel(ada, "general")
	place := drafts.Place{ChannelID: c.ID}
	long := strings.Repeat("ä", drafts.SnippetLength+50)
	if _, _, err := h.Service.SaveDraft(ada, place, long); err != nil {
		t.Fatal(err)
	}
	page, _ := h.Service.Drafts(ada, "", 0)
	if len(page.Items) != 1 || page.Items[0].Markdown != "" || page.Items[0].Snippet != long[:2*drafts.SnippetLength] {
		t.Errorf("list: %+v", page.Items)
	}
	if d, err := h.Service.DraftAt(ada, place); err != nil || d.Markdown != long {
		t.Errorf("at the place: %d characters, %v", len([]rune(d.Markdown)), err)
	}
	if _, err := h.Service.DraftAt(ada, drafts.Place{ChannelID: uuid.NewV7()}); !errors.Is(err, drafts.ErrNotFound) {
		t.Errorf("no draft there: %v", err)
	}
}

// One person keeps at most MaxDrafts; changing one of them always works.
func TestDraftsAreBounded(t *testing.T) {
	h := draftstest.NewHarness(t)
	ada, _ := h.Person()
	c := h.Channel(ada, "general")
	var last drafts.Place
	for range drafts.MaxDrafts {
		last = drafts.Place{ChannelID: c.ID, ThreadRootID: h.Post(ada, c.ID, "root").ID}
		if _, _, err := h.Service.SaveDraft(ada, last, "draft"); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := h.Service.SaveDraft(ada, drafts.Place{ChannelID: c.ID}, "one more"); !errors.Is(err, drafts.ErrConflict) {
		t.Errorf("beyond the bound: %v", err)
	}
	if _, _, err := h.Service.SaveDraft(ada, last, "changed"); err != nil {
		t.Errorf("change one: %v", err)
	}
}

// Saving or deleting a draft writes a post, so a key needs chat:write.
func TestADraftNeedsAKeyThatMayPost(t *testing.T) {
	h := draftstest.NewHarness(t)
	ada, adaID := h.Person()
	c := h.Channel(ada, "general")
	reader := h.Key(adaID, identity.ScopeScheduleWrite)
	if _, _, err := h.Service.SaveDraft(reader, drafts.Place{ChannelID: c.ID}, "hi"); !errors.Is(err, drafts.ErrForbidden) {
		t.Errorf("save: %v", err)
	}
	d, _, _ := h.Service.SaveDraft(ada, drafts.Place{ChannelID: c.ID}, "mine")
	if err := h.Service.DeleteDraft(reader, d.ID); !errors.Is(err, drafts.ErrForbidden) {
		t.Errorf("delete: %v", err)
	}
}
