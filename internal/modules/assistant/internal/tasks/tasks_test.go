// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tasks_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
)

func TestAFollowUpWakesTheAssistantInItsThread(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Person()
	bot, botID := h.Assistant(uuid.UUID{})
	general := h.Channel(ada, "general")
	h.Join(ada, general.ID, botID)
	root := h.Post(ada, general.ID, "check back on Friday")

	f, err := h.Service.FollowUp(bot, tasks.NewFollowUp{Depth: 1,
		For: adaID, ChannelID: general.ID, ThreadRootID: root.ID, Asked: chat.AskedByMention,
		Instruction: "Check whether the migration finished.", At: h.Now.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("follow up: %v", err)
	}
	_, err = h.Service.FollowUp(bot, tasks.NewFollowUp{Depth: 1, For: adaID, ChannelID: general.ID, Instruction: "x", At: h.Now.Add(-time.Minute)})
	if !errors.Is(err, tasks.ErrInvalidInput) {
		t.Fatalf("a time in the past: %v", err)
	}
	h.Now = h.Now.Add(2 * time.Hour)
	h.Run()
	jobs := h.ChatStore.Jobs()
	if len(jobs) != 1 {
		t.Fatalf("jobs = %d, want 1", len(jobs))
	}
	j := jobs[0]
	if j.AssistantID != botID || j.RequestedBy != adaID || j.ThreadRootID != root.ID || j.Wake == nil ||
		j.Wake.Kind != wakes.WakeFollowUp || j.Wake.Instruction != f.Instruction || j.Asked != chat.AskedByMention {
		t.Fatalf("job = %+v", j)
	}
	if page, _ := h.Service.AssistantTasks(ada, uuid.UUID{}, uuid.UUID{}, 10); len(page.Items) != 0 {
		t.Fatalf("the follow-up stays after it woke: %+v", page.Items)
	}
	// A second round wakes nothing again.
	h.Run()
	if jobs := h.ChatStore.Jobs(); len(jobs) != 0 {
		t.Fatalf("woken twice: %+v", jobs)
	}
}

func TestAFollowUpInAThreadThatIsGoneEnds(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Person()
	bot, botID := h.Assistant(uuid.UUID{})
	general := h.Channel(ada, "general")
	h.Join(ada, general.ID, botID)
	root := h.Post(ada, general.ID, "check back")
	_, err := h.Service.FollowUp(bot, tasks.NewFollowUp{
		Depth: 1, For: adaID, ChannelID: general.ID, ThreadRootID: root.ID, Asked: chat.AskedByMention, Instruction: "x", At: h.Now.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("follow up: %v", err)
	}
	if err := h.Parts.Delete(ada, root.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	h.Now = h.Now.Add(2 * time.Hour)
	h.Run()
	if jobs := h.ChatStore.Jobs(); len(jobs) != 0 {
		t.Fatalf("woke in a deleted thread: %+v", jobs)
	}
	if page, _ := h.Service.AssistantTasks(ada, uuid.UUID{}, uuid.UUID{}, 10); len(page.Items) != 0 {
		t.Fatalf("kept: %+v", page.Items)
	}
}

func TestARecurringTaskRunsInItsOwnersDirectConversation(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	bot, botID := h.Assistant(adaID)
	h.ChatAccounts[botID] = true
	incidents := h.Channel(ada, "incidents")
	first := time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC)

	_, err := h.Service.Recurring(bot, tasks.NewRecurring{For: bobID, Instruction: "x", First: first, Repeat: tasks.RepeatDaily, TimeZone: "UTC"})
	if !errors.Is(err, tasks.ErrForbidden) {
		t.Fatalf("a task for someone else: %v, want ErrForbidden", err)
	}
	task, err := h.Service.Recurring(bot, tasks.NewRecurring{
		For: adaID, ChannelID: incidents.ID, Instruction: "Summarize #incidents.", First: first, Repeat: tasks.RepeatDaily, TimeZone: "Europe/Vienna",
	})
	if err != nil {
		t.Fatalf("recurring: %v", err)
	}
	h.Now = first.Add(time.Minute)
	h.Run()
	jobs := h.ChatStore.Jobs()
	if len(jobs) != 1 || jobs[0].Wake == nil || jobs[0].Wake.Kind != wakes.WakeTask || jobs[0].Wake.ScopeID != incidents.ID ||
		jobs[0].Asked != chat.AskedByDirect || jobs[0].RequestedBy != adaID {
		t.Fatalf("jobs = %+v", jobs)
	}
	dm, err := h.Chats.Chats.Channel(ada, jobs[0].ChannelID)
	if err != nil || dm.Kind != chat.KindDirect {
		t.Fatalf("answered in %+v (%v), want Ada's direct conversation", dm, err)
	}
	page, err := h.Service.AssistantTasks(ada, uuid.UUID{}, uuid.UUID{}, 10)
	if err != nil || len(page.Items) != 1 || !page.Items[0].RunAt.Equal(first.Add(24*time.Hour)) {
		t.Fatalf("tasks = %+v (%v), want the next run a day later", page.Items, err)
	}
	if err := h.Service.CancelAssistantTask(ada, task.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if page, _ := h.Service.AssistantTasks(ada, uuid.UUID{}, uuid.UUID{}, 10); len(page.Items) != 0 {
		t.Fatalf("kept after canceling: %+v", page.Items)
	}
}

func TestTheAssistantsOwnerListsAndCancelsItsTasks(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Person()
	bob, bobID := h.Person()
	bot, botID := h.Assistant(adaID)
	general := h.Channel(bob, "general")
	h.Join(bob, general.ID, botID)
	root := h.Post(bob, general.ID, "export it")
	reply, err := h.Parts.Post(bot, general.ID, chat.NewMessage{Markdown: "working", ThreadRootID: root.ID})
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	job, err := h.Service.FollowLongJob(bot, tasks.NewLongJob{
		For: bobID, ChannelID: general.ID, ThreadRootID: root.ID, Asked: chat.AskedByMention, ReplyID: reply.ID,
		ServerID: uuid.NewV7(), Tool: "files__export", RemoteID: "task-1", Status: "starting",
	})
	if err != nil {
		t.Fatalf("follow long job: %v", err)
	}
	if _, err := h.Service.AssistantTasks(bob, botID, uuid.UUID{}, 10); !errors.Is(err, tasks.ErrNotFound) {
		t.Fatalf("Bob lists Ada's assistant: %v", err)
	}
	page, err := h.Service.AssistantTasks(ada, botID, uuid.UUID{}, 10)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("owner's list = %+v (%v)", page.Items, err)
	}
	if err := h.Service.LongJobProgress(t.Context(), job.ID, "half done"); err != nil {
		t.Fatalf("progress: %v", err)
	}
	if err := h.Service.CancelAssistantTask(ada, job.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	got, err := h.Service.LongJob(t.Context(), job.ID)
	if err != nil || !got.Canceled || got.Status != "half done" {
		t.Fatalf("long job = %+v (%v), want canceled", got, err)
	}
	if len(h.Store.Events()) == 0 {
		t.Fatal("no assistant-tasks.changed")
	}
	if err := h.Service.EndLongJob(t.Context(), job.ID); err != nil {
		t.Fatalf("end: %v", err)
	}
	if err := h.Service.EndLongJob(t.Context(), job.ID); err != nil {
		t.Fatalf("end again: %v", err)
	}
}

// A person keeps at most MaxTasks follow-ups, tasks and long jobs; the
// reminders an assistant sets count apart (the reminders module). A key
// limited to channels lists none.
func TestAPersonsTasksAreBounded(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Person()
	bot, botID := h.Assistant(adaID)
	general := h.Channel(ada, "general")
	h.Join(ada, general.ID, botID)
	followUp := tasks.NewFollowUp{Depth: 1, For: adaID, ChannelID: general.ID, Asked: chat.AskedByMention, Instruction: "Look again.", At: h.Now.Add(time.Hour)}
	for range tasks.MaxTasks {
		if _, err := h.Service.FollowUp(bot, followUp); err != nil {
			t.Fatalf("follow up: %v", err)
		}
	}
	if _, err := h.Service.FollowUp(bot, followUp); !errors.Is(err, tasks.ErrConflict) {
		t.Fatalf("past the bound: %v, want ErrConflict", err)
	}
	limited := channelKey(t, adaID)
	if _, err := h.Service.AssistantTasks(limited, uuid.UUID{}, uuid.UUID{}, 10); !errors.Is(err, tasks.ErrForbidden) {
		t.Fatalf("a key limited to channels: %v", err)
	}
}

// Another person's item shows its assistant's owner what it does and
// where only while the owner reads its channel; otherwise its kind and
// time, and the owner may still cancel it.
func TestTheAssistantsOwnerSeesAnotherPersonsItemOnlyWhereTheyRead(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Person()
	bob, bobID := h.Person()
	bot, botID := h.Assistant(adaID)
	hr, err := h.Parts.CreateChannel(bob, channels.NewChannel{Name: "hr", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	h.Join(bob, hr.ID, botID)
	root := h.Post(bob, hr.ID, "check the salaries on Friday")
	f, err := h.Service.FollowUp(bot, tasks.NewFollowUp{Depth: 1,
		For: bobID, ChannelID: hr.ID, ThreadRootID: root.ID, Asked: chat.AskedByMention, Instruction: "Compare the salaries.", At: h.Now.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("follow up: %v", err)
	}
	page, err := h.Service.AssistantTasks(ada, botID, uuid.UUID{}, 10)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("owner's list = %+v (%v)", page.Items, err)
	}
	if got := page.Items[0]; !got.Withheld || got.Instruction != "" || got.ChannelID != (uuid.UUID{}) || got.ThreadRootID != (uuid.UUID{}) ||
		got.Kind != tasks.KindFollowUp || !got.RunAt.Equal(f.RunAt) || got.UserID != bobID {
		t.Fatalf("withheld item = %+v", got)
	}
	if mine, _ := h.Service.AssistantTasks(bob, uuid.UUID{}, uuid.UUID{}, 10); len(mine.Items) != 1 || mine.Items[0].Withheld || mine.Items[0].Instruction == "" {
		t.Fatalf("Bob's own list = %+v", mine.Items)
	}
	h.Join(bob, hr.ID, adaID)
	if page, _ := h.Service.AssistantTasks(ada, botID, uuid.UUID{}, 10); page.Items[0].Withheld || page.Items[0].Instruction != "Compare the salaries." {
		t.Fatalf("a member's list = %+v", page.Items)
	}
	if err := h.Service.CancelAssistantTask(ada, f.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
}

// A follow-up set with an API key wakes for its person as that key: an
// assistant that is no member of the conversation any more reads it only
// as far as the key may read chat there, its documents not without
// documents:read.
func TestAFollowUpWakesAsTheKeyItWasSetWith(t *testing.T) {
	h := newHarness(t)
	invoked := &chattest.Invocations{}
	h.Chats.Chats.SetInvocations(invoked)
	ada, adaID := h.Person()
	bot, botID := h.Assistant(uuid.UUID{})
	general := h.Channel(ada, "general")
	h.Join(ada, general.ID, botID)
	keyed, err := identity.PrincipalFrom(h.Key(adaID, identity.ScopeChatRead, identity.ScopeChatWrite))
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.Service.FollowUp(bot, tasks.NewFollowUp{Depth: 1,
		For: adaID, KeyID: keyed.KeyID, ChannelID: general.ID, Asked: chat.AskedByMention,
		Instruction: "Check whether the migration finished.", At: h.Now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Parts.RemoveMember(ada, general.ID, botID); err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(2 * time.Hour)
	h.Run()
	calls := invoked.Calls
	if len(calls) != 1 || calls[0].AskerReads != (chat.Grant{Reach: chat.ReachConversation}) {
		t.Errorf("the port was told %+v", calls)
	}
}
