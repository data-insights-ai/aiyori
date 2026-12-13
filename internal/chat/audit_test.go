// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

func TestChannelChangesReachTheAuditLogWithoutContent(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "plans", chat.KindPublic)
	topic := "the secret plan"
	if _, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Topic: &topic}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Channels.Join(bob, c.ID); err != nil {
		t.Fatal(err)
	}
	m := h.Post(bob, c.ID, "my words")
	upload := h.Upload(bob, c.ID, "draft.txt", "draft")
	steps := []error{
		h.Files.DeleteUpload(bob, upload.ID),
		h.Messages.Delete(bob, m.ID),
		h.Messages.Delete(bob, m.ID), // deleted already: nothing new happens
		h.Channels.RemoveMember(ada, c.ID, bobID),
	}
	for i, err := range steps {
		if err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	want := []audit.Action{audit.ChannelCreated, audit.ChannelUpdated, audit.MemberAdded, audit.AttachmentDeleted, audit.MessageDeleted, audit.MemberRemoved}
	if got := h.Audit.Actions(); !slices.Equal(got, want) {
		t.Errorf("recorded %v, want %v", got, want)
	}
	for _, e := range h.Audit.Entries() {
		for _, v := range e.Details {
			if strings.Contains(v, "secret") || strings.Contains(v, "words") {
				t.Errorf("%s carries content: %v", e.Action, e.Details)
			}
		}
	}
	removed := h.Audit.Entries()[5]
	if removed.Target != "channels/"+c.ID.String()+"/members/"+bobID.String() || removed.Actor == (uuid.UUID{}) {
		t.Errorf("removal %+v", removed)
	}
}
