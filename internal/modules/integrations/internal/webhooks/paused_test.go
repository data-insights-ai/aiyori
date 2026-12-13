// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// A webhook does not outlive its creator's access: when the creator leaves
// the channel, their webhooks there pause, take no posts and send nothing,
// the other owners hear of it, and one of them resumes it as its creator,
// which settles what they heard.
func TestACreatorsWebhooksPauseWhenTheyLeaveUntilAnOwnerResumesThem(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, aliceID := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(alice, "deploys", chat.KindPublic)
	if err := h.ChatData.InsertMember(t.Context(), chat.Member{ChannelID: c.ID, UserID: bobID, Role: chat.RoleOwner, JoinedAt: h.Now}); err != nil {
		t.Fatal(err)
	}
	in := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Deploy"})
	out := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindOutgoing, Name: "CI", URL: "https://ci.example.org/hook"})

	if err := h.Parts.RemoveMember(alice, c.ID, aliceID); err != nil {
		t.Fatal(err)
	}
	h.Heard(chat.MemberRemoved, chat.Event{ChannelID: c.ID, UserID: aliceID})
	h.Heard(chat.MemberRemoved, chat.Event{ChannelID: c.ID, UserID: aliceID}) // the job again pauses nothing more

	msg := webhooks.IncomingMessage{Markdown: "live"}
	if _, err := h.Receive(t.Context(), in.ID, in.Secret, msg); !errors.Is(err, webhooks.ErrPaused) {
		t.Errorf("a post through a paused webhook: %v", err)
	}
	h.Posted(h.Post(bob, c.ID, "deploy"))
	if d := h.Store.AllDeliveries(); len(d) != 0 {
		t.Errorf("a paused webhook queued %+v", d)
	}
	told := h.Store.Notified()
	if len(told) != 2 {
		t.Fatalf("told %+v, want bob once per webhook", told)
	}
	var inPaused uuid.UUID
	for _, m := range told {
		r := m.(notify.Request)
		if r.Subject.ID == in.ID {
			inPaused = r.ID
		}
		if r.Recipients[0] != (notify.Recipient{UserID: bobID, Source: webhooks.SourceWebhookPaused}) || r.ChannelID != c.ID {
			t.Errorf("request %+v", r)
		}
	}

	if _, err := h.Webhooks.ResumeWebhook(alice, out.ID); err == nil {
		t.Error("the creator who left resumed it")
	}
	got, err := h.Webhooks.ResumeWebhook(bob, in.ID)
	if err != nil || got.PausedAt != nil || got.CreatedBy != bobID {
		t.Fatalf("resumed %+v, %v", got, err)
	}
	if n := h.Store.Notified(); len(n) != 3 || n[2] != (notify.Gone{UserID: bobID, ChannelID: c.ID, RequestID: inPaused}) {
		t.Errorf("after the resume %+v, want its notification gone", n)
	}
	if _, err := h.Receive(t.Context(), in.ID, in.Secret, msg); err != nil {
		t.Errorf("a post after the resume: %v", err)
	}
	if _, err := h.Webhooks.ResumeWebhook(bob, in.ID); !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("resumed twice: %v", err)
	}
}

// The resume settles the notice of everyone the pause told, also of an
// owner who left the channel since.
func TestAResumeSettlesTheNoticesOfFormerOwnersToo(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, aliceID := h.Member()
	bob, bobID := h.Member()
	_, carolID := h.Member()
	c := h.Channel(alice, "deploys", chat.KindPublic)
	for _, id := range []uuid.UUID{bobID, carolID} {
		if err := h.ChatData.InsertMember(t.Context(), chat.Member{ChannelID: c.ID, UserID: id, Role: chat.RoleOwner, JoinedAt: h.Now}); err != nil {
			t.Fatal(err)
		}
	}
	in := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Deploy"})
	if err := h.Parts.RemoveMember(alice, c.ID, aliceID); err != nil {
		t.Fatal(err)
	}
	h.Heard(chat.MemberRemoved, chat.Event{ChannelID: c.ID, UserID: aliceID})
	requests := map[uuid.UUID]uuid.UUID{}
	for _, m := range h.Store.Notified() {
		r := m.(notify.Request)
		requests[r.Recipients[0].UserID] = r.ID
	}
	if len(requests) != 2 {
		t.Fatalf("told %v, want bob and carol", requests)
	}
	if err := h.Parts.RemoveMember(bob, c.ID, carolID); err != nil {
		t.Fatal(err)
	}

	if _, err := h.Webhooks.ResumeWebhook(bob, in.ID); err != nil {
		t.Fatal(err)
	}
	var gone []notify.Gone
	for _, m := range h.Store.Notified()[2:] {
		gone = append(gone, m.(notify.Gone))
	}
	for _, id := range []uuid.UUID{bobID, carolID} {
		if !slices.Contains(gone, notify.Gone{UserID: id, ChannelID: c.ID, RequestID: requests[id]}) {
			t.Errorf("after the resume %+v, want %s's notice gone", gone, id)
		}
	}
}

// The round pauses what no job paused: the webhooks of a creator who left
// the channel or whose account was disabled without the module hearing
// it. A privileged webhook and one whose creator kept access work on, and
// a round that runs again pauses nothing more.
func TestTheRoundPausesTheWebhooksOfCreatorsWhoLostAccess(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, aliceID := h.Member()
	bob, _ := h.Member()
	carol, carolID := h.Member()
	admin, adminID := h.Admin()
	c := h.Channel(alice, "deploys", chat.KindPublic)
	for _, id := range []uuid.UUID{carolID, adminID} {
		if err := h.ChatData.InsertMember(t.Context(), chat.Member{ChannelID: c.ID, UserID: id, Role: chat.RoleOwner, JoinedAt: h.Now}); err != nil {
			t.Fatal(err)
		}
	}
	left := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Deploy"})
	disabled := h.Webhook(carol, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Build"})
	privileged := h.Webhook(admin, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Ops"})
	kept := h.Webhook(bob, h.Channel(bob, "builds", chat.KindPublic).ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "CI"})
	if err := h.Parts.RemoveMember(alice, c.ID, aliceID); err != nil {
		t.Fatal(err)
	}
	h.Accounts[carolID], h.Accounts[adminID] = false, false

	if n, err := h.Webhooks.PauseOrphaned(t.Context()); err != nil || n != 2 {
		t.Fatalf("paused %d: %v, want 2", n, err)
	}
	for _, w := range []integrations.Issued{left, disabled, privileged, kept} {
		got, err := h.Store.IntegrationByID(t.Context(), w.ID)
		want := w.ID == left.ID || w.ID == disabled.ID
		if err != nil || (got.PausedAt != nil) != want {
			t.Errorf("%s paused %v, want %v: %v", got.Name, got.PausedAt, want, err)
		}
	}
	if n, err := h.Webhooks.PauseOrphaned(t.Context()); err != nil || n != 0 {
		t.Errorf("the round again paused %d: %v", n, err)
	}
}

// An admin manages every channel's webhooks: one who resumed a webhook
// from outside its channel keeps it working through the round.
func TestTheRoundLeavesAWebhookAnAdminResumedFromOutside(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, aliceID := h.Member()
	admin, adminID := h.Admin()
	c := h.Channel(alice, "deploys", chat.KindPublic)
	_, bobID := h.Member()
	if err := h.ChatData.InsertMember(t.Context(), chat.Member{ChannelID: c.ID, UserID: bobID, Role: chat.RoleOwner, JoinedAt: h.Now}); err != nil {
		t.Fatal(err)
	}
	in := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Deploy"})
	if err := h.Parts.RemoveMember(alice, c.ID, aliceID); err != nil {
		t.Fatal(err)
	}
	h.Heard(chat.MemberRemoved, chat.Event{ChannelID: c.ID, UserID: aliceID})
	resumed, err := h.Webhooks.ResumeWebhook(admin, in.ID)
	if err != nil || resumed.CreatedBy != adminID || resumed.Privileged {
		t.Fatalf("resumed %+v, %v", resumed, err)
	}
	if n, err := h.Webhooks.PauseOrphaned(t.Context()); err != nil || n != 0 {
		t.Errorf("the round paused %d: %v", n, err)
	}
	if got, _ := h.Store.IntegrationByID(t.Context(), in.ID); got.PausedAt != nil {
		t.Errorf("paused at %v", got.PausedAt)
	}
}

// A webhook the round cannot pause keeps the round from no other: it
// pauses the rest, says which one failed, and tries it again next round.
func TestTheRoundGoesOnPastAWebhookItCannotPause(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, aliceID := h.Member()
	_, bobID := h.Member()
	c := h.Channel(alice, "deploys", chat.KindPublic)
	if err := h.ChatData.InsertMember(t.Context(), chat.Member{ChannelID: c.ID, UserID: bobID, Role: chat.RoleOwner, JoinedAt: h.Now}); err != nil {
		t.Fatal(err)
	}
	first := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Deploy"})
	second := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Build"})
	if err := h.Parts.RemoveMember(alice, c.ID, aliceID); err != nil {
		t.Fatal(err)
	}
	broken := errors.New("the database is down")
	h.Store.FailPause(first.ID, broken)

	n, err := h.Webhooks.PauseOrphaned(t.Context())
	if n != 1 || !errors.Is(err, broken) {
		t.Errorf("paused %d: %v, want 1 and the failure", n, err)
	}
	if got, _ := h.Store.IntegrationByID(t.Context(), second.ID); got.PausedAt == nil {
		t.Error("the webhook after the failing one works on")
	}
	h.Store.FailPause(first.ID, nil)
	if n, err := h.Webhooks.PauseOrphaned(t.Context()); n != 1 || err != nil {
		t.Errorf("the next round paused %d: %v, want the one left", n, err)
	}
}

// The round and the job of a member leaving judge alike: a webhook whose
// creator is an enabled admin stays working when they leave its channel.
func TestAnAdminCreatorLeavingPausesNothing(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, aliceID := h.Member()
	admin, adminID := h.Admin()
	_, bobID := h.Member()
	c := h.Channel(alice, "deploys", chat.KindPublic)
	if err := h.ChatData.InsertMember(t.Context(), chat.Member{ChannelID: c.ID, UserID: adminID, Role: chat.RoleOwner, JoinedAt: h.Now}); err != nil {
		t.Fatal(err)
	}
	if err := h.ChatData.InsertMember(t.Context(), chat.Member{ChannelID: c.ID, UserID: bobID, Role: chat.RoleOwner, JoinedAt: h.Now}); err != nil {
		t.Fatal(err)
	}
	in := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Deploy"})
	if err := h.Parts.RemoveMember(alice, c.ID, aliceID); err != nil {
		t.Fatal(err)
	}
	h.Heard(chat.MemberRemoved, chat.Event{ChannelID: c.ID, UserID: aliceID})
	if _, err := h.Webhooks.ResumeWebhook(admin, in.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.Parts.RemoveMember(admin, c.ID, adminID); err != nil {
		t.Fatal(err)
	}
	h.Heard(chat.MemberRemoved, chat.Event{ChannelID: c.ID, UserID: adminID})
	if got, _ := h.Store.IntegrationByID(t.Context(), in.ID); got.PausedAt != nil {
		t.Errorf("paused at %v when its admin creator left", got.PausedAt)
	}
}

// The round reads each channel's members once, however many working
// webhooks the channel has.
func TestTheRoundReadsAChannelOnce(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	c := h.Channel(alice, "deploys", chat.KindPublic)
	for _, name := range []string{"Deploy", "Build", "Test"} {
		h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: name})
	}
	before := h.ChatData.MemberListings()
	n, err := h.Webhooks.PauseOrphaned(t.Context())
	if err != nil || n != 0 {
		t.Fatalf("paused %d: %v", n, err)
	}
	if got := h.ChatData.MemberListings() - before; got != 1 {
		t.Errorf("read the channel's members %d times, want once", got)
	}
}
