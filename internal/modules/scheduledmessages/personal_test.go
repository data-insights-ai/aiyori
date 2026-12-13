// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages_test

import (
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/scheduledmessagestest"
)

func TestAPersonsMessagesAreReadInFullAndErased(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, adaID := h.Person()
	bob, bobID := h.Person()
	c := h.Channel(ada, "general")
	h.Join(ada, c.ID, bobID)
	if _, err := h.Service.Schedule(ada, scheduledmessages.NewScheduled{ChannelID: c.ID, Markdown: "later", SendAt: h.Now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Service.Schedule(bob, scheduledmessages.NewScheduled{ChannelID: c.ID, Markdown: "stays", SendAt: h.Now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if all, err := h.Service.AllOf(t.Context(), adaID); err != nil || len(all) != 1 || all[0].Markdown != "later" {
		t.Fatalf("data: %+v, %v", all, err)
	}
	if err := h.Service.DeleteAllOf(t.Context(), adaID); err != nil {
		t.Fatal(err)
	}
	if all, _ := h.Service.AllOf(t.Context(), adaID); len(all) != 0 {
		t.Errorf("left after erasure: %+v", all)
	}
	if all, _ := h.Service.AllOf(t.Context(), bobID); len(all) != 1 {
		t.Errorf("another person's message went: %+v", all)
	}
}
