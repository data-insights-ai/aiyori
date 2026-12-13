// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/scheduledmessagestest"
)

func TestAScheduledMessageIsPostedAtItsTimeAsItsAuthor(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, adaID := h.Person()
	c := h.Channel(ada, "general")
	m := h.Schedule(ada, c.ID, "good morning", 30*time.Minute)
	if n := h.Run(); n != 0 || len(h.Messages(ada, c.ID)) != 0 {
		t.Fatalf("sent early: %d", n)
	}
	h.Now = h.Now.Add(30 * time.Minute)
	if n := h.Run(); n != 1 {
		t.Fatalf("handled %d", n)
	}
	page, _ := h.Parts.Messages(ada, c.ID, uuid.UUID{}, 10)
	if len(page.Items) != 1 || page.Items[0].AuthorID != adaID || page.Items[0].Markdown != "good morning" {
		t.Fatalf("posted: %+v", page.Items)
	}
	if _, err := h.Service.ScheduledMessage(ada, m.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("a sent message leaves the list: %v", err)
	}
	if h.Run() != 0 || len(h.Messages(ada, c.ID)) != 1 {
		t.Error("sent twice")
	}
	if len(h.EventsOf(scheduledmessages.ScheduledChanged)) != 2 {
		t.Errorf("events: %+v", h.Store.Events())
	}
}

func TestAScheduledReplyGoesToItsThread(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, _ := h.Person()
	c := h.Channel(ada, "general")
	root := h.Post(ada, c.ID, "root")
	_, err := h.Service.Schedule(ada, scheduledmessages.NewScheduled{
		ChannelID: c.ID, ThreadRootID: root.ID, Markdown: "later reply", SendAt: h.Now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(time.Hour)
	h.Run()
	replies, _ := h.Parts.Replies(ada, root.ID, uuid.UUID{}, 10)
	if len(replies.Items) != 1 || replies.Items[0].Markdown != "later reply" {
		t.Errorf("replies: %+v", replies.Items)
	}
}

// A scheduled first message is posted with its priority; a reply takes none.
func TestAScheduledMessageKeepsItsPriority(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, _ := h.Person()
	c := h.Channel(ada, "general")
	urgent := chat.Priority{Level: chat.PriorityUrgent, RequestAck: true}
	_, err := h.Service.Schedule(ada, scheduledmessages.NewScheduled{ChannelID: c.ID, Priority: urgent, Markdown: "deploy now", SendAt: h.Now.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	root := h.Post(ada, c.ID, "root")
	reply := scheduledmessages.NewScheduled{ChannelID: c.ID, ThreadRootID: root.ID, Priority: urgent, Markdown: "x", SendAt: h.Now.Add(time.Hour)}
	if _, err := h.Service.Schedule(ada, reply); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a reply with a priority: %v, want invalid input", err)
	}
	h.Now = h.Now.Add(time.Hour)
	h.Run()
	page, _ := h.Parts.Messages(ada, c.ID, uuid.UUID{}, 10)
	if len(page.Items) != 2 || page.Items[0].Priority != urgent {
		t.Errorf("posted: %+v", page.Items)
	}
}

func TestSchedulingChecksTextTimeAndAccess(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, adaID := h.Person()
	bob, _ := h.Person()
	c := h.Channel(ada, "general")
	place := scheduledmessages.Place{ChannelID: c.ID}
	soon, tooFar := h.Now.Add(time.Hour), h.Now.Add(scheduledmessages.MaxAhead+time.Hour)
	cases := map[string]struct {
		in   scheduledmessages.NewScheduled
		want error
	}{
		"no text":        {scheduledmessages.NewScheduled{Place: place, SendAt: h.Now.Add(time.Hour)}, chat.ErrInvalidInput},
		"in the past":    {scheduledmessages.NewScheduled{Place: place, Markdown: "x", SendAt: h.Now}, scheduledmessages.ErrInvalidInput},
		"too far":        {scheduledmessages.NewScheduled{Place: place, Markdown: "x", SendAt: tooFar}, scheduledmessages.ErrInvalidInput},
		"also, no reply": {scheduledmessages.NewScheduled{Place: place, Markdown: "x", SendAt: soon, AlsoInChannel: true}, scheduledmessages.ErrInvalidInput},
	}
	for name, tc := range cases {
		if _, err := h.Service.Schedule(ada, tc.in); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err := h.Service.Schedule(bob, scheduledmessages.NewScheduled{Place: place, Markdown: "x", SendAt: h.Now.Add(time.Hour)})
	if !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("not a member: %v", err)
	}
	principal := identity.Principal{UserID: adaID, Role: identity.RoleMember, KeyID: uuid.NewV7(), Scopes: []string{identity.ScopeScheduleWrite}}
	key := identity.WithPrincipal(t.Context(), principal)
	_, err = h.Service.Schedule(key, scheduledmessages.NewScheduled{Place: place, Markdown: "x", SendAt: h.Now.Add(time.Hour)})
	if !errors.Is(err, scheduledmessages.ErrForbidden) {
		t.Errorf("a key that may not post: %v", err)
	}
}

func TestAScheduledMessageIsEditedRescheduledAndCancelled(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, _ := h.Person()
	bob, _ := h.Person()
	c := h.Channel(ada, "general")
	m := h.Schedule(ada, c.ID, "draft", time.Hour)
	later := h.Now.Add(2 * time.Hour)
	edited, err := h.Service.UpdateScheduled(ada, m.ID, scheduledmessages.ScheduledChange{Markdown: new("final"), SendAt: &later})
	if err != nil || edited.Markdown != "final" || !edited.SendAt.Equal(later) {
		t.Fatalf("edit: %+v, %v", edited, err)
	}
	if _, err := h.Service.UpdateScheduled(bob, m.ID, scheduledmessages.ScheduledChange{Markdown: new("mine")}); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("someone else's: %v", err)
	}
	h.Now = h.Now.Add(time.Hour)
	if h.Run(); len(h.Messages(ada, c.ID)) != 0 {
		t.Error("sent at the old time")
	}
	if err := h.Service.CancelScheduled(ada, m.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	h.Now = later
	if h.Run(); len(h.Messages(ada, c.ID)) != 0 {
		t.Error("a canceled message was sent")
	}
}

func TestAMessageThatCannotBeSentFailsWithItsReason(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, _ := h.Person()
	bob, bobID := h.Person()
	carol, carolID := h.Person()
	general := h.Channel(ada, "general")
	archived := h.Channel(ada, "old")
	root := h.Post(ada, general.ID, "root")
	for _, who := range []context.Context{bob, carol} {
		if _, err := h.Parts.Join(who, general.ID); err != nil {
			t.Fatal(err)
		}
	}
	dm, daveID := directWithSomeone(ada, h)
	thread, err := h.Service.Schedule(ada, scheduledmessages.NewScheduled{
		ChannelID: general.ID, ThreadRootID: root.ID, Markdown: "reply", SendAt: h.Now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		ctx  context.Context
		m    scheduledmessages.Scheduled
		want scheduledmessages.Failure
	}{
		{bob, h.Schedule(bob, general.ID, "after leaving", time.Hour), scheduledmessages.FailureAccessLost},
		{carol, h.Schedule(carol, general.ID, "after being disabled", time.Hour), scheduledmessages.FailureAccountDisabled},
		{ada, h.Schedule(ada, archived.ID, "into the archive", time.Hour), scheduledmessages.FailureChannelArchived},
		{ada, thread, scheduledmessages.FailureThreadUnavailable},
		{ada, h.Schedule(ada, dm.ID, "to dave", time.Hour), scheduledmessages.FailureRecipientDeactivated},
	}
	if err := h.Parts.RemoveMember(bob, general.ID, bobID); err != nil {
		t.Fatal(err)
	}
	h.Accounts.Enabled[carolID] = false
	h.Accounts.Enabled[daveID] = false
	h.ChatAccounts[daveID] = false
	if _, err := h.Parts.UpdateChannel(ada, archived.ID, channels.ChannelChange{Archived: new(true)}); err != nil {
		t.Fatal(err)
	}
	if err := h.Parts.Delete(ada, root.ID); err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(time.Hour)
	h.Run()
	for _, tc := range cases {
		got, err := h.Service.ScheduledMessage(tc.ctx, tc.m.ID)
		if err != nil || got.State != scheduledmessages.StateFailed || got.Failure != tc.want {
			t.Errorf("%q: %+v, %v", tc.m.Markdown, got, err)
		}
	}
	if texts := h.Messages(ada, general.ID); len(texts) != 1 {
		t.Errorf("posted: %q", texts)
	}
	failed := cases[2].m
	_, err = h.Service.UpdateScheduled(ada, failed.ID, scheduledmessages.ScheduledChange{Markdown: new("again")})
	if !errors.Is(err, scheduledmessages.ErrInvalidInput) {
		t.Errorf("a failed message needs a new time: %v", err)
	}
}

// directWithSomeone opens a direct conversation of ctx with a new person.
func directWithSomeone(ctx context.Context, h *scheduledmessagestest.Harness) (chat.ChannelView, uuid.UUID) {
	h.T.Helper()
	_, id := h.Person()
	dm, err := h.Parts.OpenDirect(ctx, []uuid.UUID{id})
	if err != nil {
		h.T.Fatal(err)
	}
	return dm, id
}

// An assistant with a key that may post schedules its own messages:
// they are posted as the assistant and carry its kind, and stop
// when the assistant is disabled, like a person's.
func TestAnAssistantSchedulesAsItself(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, _ := h.Person()
	bot := uuid.NewV7()
	h.Accounts.Enabled[bot], h.Assistants[bot] = true, true
	key := h.Key(bot, identity.ScopeChatWrite, identity.ScopeScheduleWrite)
	c := h.Channel(ada, "general")
	if _, err := h.Parts.Join(key, c.ID); err != nil {
		t.Fatal(err)
	}
	first := h.Schedule(key, c.ID, "daily summary", time.Hour)
	second := h.Schedule(key, c.ID, "another one", 2*time.Hour)
	h.Now = h.Now.Add(time.Hour)
	h.Run()
	// Above the line that the assistant joined.
	page, _ := h.Parts.Messages(ada, c.ID, uuid.UUID{}, 10)
	if len(page.Items) != 2 || page.Items[0].AuthorID != bot || page.Items[0].AuthorKind != identity.KindAssistant {
		t.Fatalf("posted: %+v (first %s)", page.Items, first.ID)
	}
	h.Accounts.Enabled[bot] = false
	h.Now = h.Now.Add(time.Hour)
	h.Run()
	if got, _ := h.Service.ScheduledMessage(key, second.ID); got.Failure != scheduledmessages.FailureAccountDisabled {
		t.Errorf("after disabling: %+v", got)
	}
}

// A message scheduled with an API key is posted with what that key may do
// at the time of sending: revoked, expired or narrowed, it posts nothing.
// One scheduled in a browser stays valid while the account is enabled.
func TestAScheduledPostEndsWithItsKey(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, adaID := h.Person()
	c := h.Channel(ada, "general")
	key := h.Key(adaID, identity.ScopeChatWrite, identity.ScopeScheduleWrite)
	p, _ := identity.PrincipalFrom(key)
	revoked := h.Schedule(key, c.ID, "revoked", time.Hour)
	narrowed := h.Schedule(key, c.ID, "narrowed", 2*time.Hour)
	session := h.Schedule(ada, c.ID, "session", 2*time.Hour)
	delete(h.Accounts.Keys, p.KeyID)
	h.Now = h.Now.Add(time.Hour)
	h.Run()
	h.Accounts.Keys[p.KeyID] = []string{identity.ScopeScheduleWrite}
	h.Now = h.Now.Add(time.Hour)
	h.Run()
	for _, m := range []scheduledmessages.Scheduled{revoked, narrowed} {
		if got, _ := h.Service.ScheduledMessage(ada, m.ID); got.Failure != scheduledmessages.FailureAccessLost {
			t.Errorf("%s: %+v", m.Markdown, got)
		}
	}
	if _, err := h.Service.ScheduledMessage(ada, session.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("the session's message is not sent: %v", err)
	}
}

// @channel and @here follow chat's rule: refused when scheduling, as for a
// post, and, should the channel grow past the limit before the time
// comes, failed with their own reason and the text kept to edit.
func TestNotifyingEveryoneIsCheckedWhenScheduledAndWhenSent(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	bob, _ := h.Person()
	ada, _ := h.Person()
	carol, _ := h.Person()
	c := h.Channel(bob, "general")
	if _, err := h.Parts.Join(ada, c.ID); err != nil {
		t.Fatal(err)
	}
	*h.NotifyAll = 1
	text := "lunch <@channel>"
	in := scheduledmessages.NewScheduled{ChannelID: c.ID, Markdown: text, SendAt: h.Now.Add(time.Hour)}
	if _, err := h.Service.Schedule(ada, in); !errors.Is(err, chat.ErrNotifyAllRefused) || !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("when scheduled: %v", err)
	}
	plain := h.Schedule(ada, c.ID, "lunch", time.Hour)
	if _, err := h.Service.UpdateScheduled(ada, plain.ID, scheduledmessages.ScheduledChange{Markdown: &text}); !errors.Is(err, chat.ErrNotifyAllRefused) {
		t.Errorf("when edited: %v", err)
	}

	*h.NotifyAll = 2
	m, err := h.Service.Schedule(ada, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Parts.Join(carol, c.ID); err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(time.Hour)
	h.Run()
	got, _ := h.Service.ScheduledMessage(ada, m.ID)
	if got.State != scheduledmessages.StateFailed || got.Failure != scheduledmessages.FailureNotifyAllRefused || got.Markdown != text {
		t.Fatalf("when sent: %+v", got)
	}
	later := h.Now.Add(time.Hour)
	if _, err := h.Service.UpdateScheduled(ada, m.ID, scheduledmessages.ScheduledChange{Markdown: new("lunch, everyone"), SendAt: &later}); err != nil {
		t.Fatalf("edit and resend: %v", err)
	}
	h.Now = later
	h.Run()
	if texts := h.Messages(ada, c.ID); !slices.Contains(texts, "lunch, everyone") {
		t.Errorf("resent: %v", texts)
	}
}

// A message an admin scheduled with an API key is sent with that key's
// rights: it notifies a channel grown past the limit, as only owners and
// admins may, when the key has chat's admin scope, and the browser
// session's message does as before; a key without it is refused.
func TestAScheduledPostActsAsAdminOnlyWithItsKeysAdminScope(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	bob, _ := h.Person()
	ada, adaID := h.Admin()
	carol, _ := h.Person()
	c := h.Channel(bob, "general")
	if _, err := h.Parts.Join(ada, c.ID); err != nil {
		t.Fatal(err)
	}
	*h.NotifyAll = 2
	plain := h.Schedule(h.Key(adaID, identity.ScopeChatWrite, identity.ScopeScheduleWrite), c.ID, "plain <@channel>", time.Hour)
	admin := h.Schedule(h.Key(adaID, identity.ScopeChatWrite, identity.ScopeChatAdminWrite, identity.ScopeScheduleWrite), c.ID, "admin <@channel>", time.Hour)
	session := h.Schedule(ada, c.ID, "session <@channel>", time.Hour)
	if _, err := h.Parts.Join(carol, c.ID); err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(time.Hour)
	h.Run()
	if got, _ := h.Service.ScheduledMessage(ada, plain.ID); got.Failure != scheduledmessages.FailureNotifyAllRefused {
		t.Errorf("a key without the admin scope: %+v", got)
	}
	for _, m := range []scheduledmessages.Scheduled{admin, session} {
		if _, err := h.Service.ScheduledMessage(ada, m.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
			t.Errorf("%s is not sent: %v", m.Markdown, err)
		}
	}
}
