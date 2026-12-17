// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers_test

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Only an admin of the workspace sets the assistant mode: not the
// channel's owner, and not with a key limited to channels, since observe
// mode sends every message to a provider at the channel side's cost.
func TestOnlyAWorkspaceAdminSetsTheAssistantMode(t *testing.T) {
	a := assistants.NewAnswers(t)
	observe := chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.Bot}
	if _, err := a.SetMode(a.Ada, observe); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("the owner: %v", err)
	}
	admin := a.WorkspaceAdmin(t)
	p, _ := identity.PrincipalFrom(admin)
	p.SessionID, p.KeyID, p.Scopes, p.Channels = uuid.UUID{}, uuid.NewV7(), []string{identity.ScopeChatAdminWrite}, []uuid.UUID{a.General}
	if _, err := a.SetMode(identity.WithPrincipal(t.Context(), p.ForOperation(identity.ScopeChatWrite)), observe); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a key limited to the channel: %v", err)
	}
	c, err := a.SetMode(admin, observe)
	if err != nil || c.AssistantMode != chat.AssistantObserve || c.ObserverID != a.Bot {
		t.Fatalf("an admin: %+v, %v", c.Channel, err)
	}
	if got, _ := a.Service.Channel(a.Bob, a.General); got.AssistantMode != chat.AssistantObserve || got.ObserverID != a.Bot {
		t.Errorf("a member reads %+v", got.Channel)
	}
	if n := chattest.CountEvents(a.Store.Events(), chat.ChannelUpdated); n == 0 {
		t.Error("no channel.updated")
	}
}

// The observer is an enabled assistant that is a member of the channel,
// named in observe mode and only there.
func TestTheObserverIsAnEnabledAssistantInTheChannel(t *testing.T) {
	a := assistants.NewAnswers(t)
	admin := a.WorkspaceAdmin(t)
	for name, c := range map[string]struct {
		set  chat.AssistantSetting
		want error
	}{
		"no observer":         {chat.AssistantSetting{Mode: chat.AssistantObserve}, chat.ErrInvalidInput},
		"an observer for off": {chat.AssistantSetting{Mode: chat.AssistantOff, ObserverID: a.Bot}, chat.ErrInvalidInput},
		"a person":            {chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.BobID}, chat.ErrInvalidInput},
		"no member":           {chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.Other}, chat.ErrConflict},
		"an unknown mode":     {chat.AssistantSetting{Mode: "always"}, chat.ErrInvalidInput},
	} {
		if _, err := a.SetMode(admin, c.set); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	a.Accounts.Accounts[a.Bot] = false
	if _, err := a.SetMode(admin, chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.Bot}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a disabled assistant: %v", err)
	}
}

// In observe mode every new message of a person with text is read by the
// observer, in the message's transaction; an assistant's message never
// is, and a message that mentions the observer is answered as a mention.
func TestObserveModeEnqueuesTheObserverForEachNewMessageOfAPerson(t *testing.T) {
	a := assistants.NewAnswers(t)
	if _, err := a.SetMode(a.WorkspaceAdmin(t), chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.Bot}); err != nil {
		t.Fatal(err)
	}
	root := a.Post(t, a.Ada, a.General, "Does anyone know the release date?", uuid.UUID{})
	reply := a.Post(t, a.Bob, a.General, "Not yet", root.ID)
	got := a.Store.Observed()
	if len(got) != 2 || got[0].MessageID != root.ID || got[0].AssistantID != a.Bot || got[0].AuthorID != a.AdaID ||
		got[1].MessageID != reply.ID || got[1].ThreadRootID != root.ID || got[0].DecisionID == got[1].DecisionID {
		t.Fatalf("jobs %+v", got)
	}
	a.Post(t, a.As(a.Bot), a.General, "I read along.", uuid.UUID{})
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" when?", uuid.UUID{})
	if got := a.Store.Observed(); len(got) != 0 {
		t.Errorf("an assistant's message or a mention of the observer: %+v", got)
	}
	if jobs := a.Store.Jobs(); len(jobs) != 1 || jobs[0].Asked != chat.AskedByMention {
		t.Errorf("the mention: %+v", jobs)
	}
}

// The observer opens its answer to a message it chose to answer, once,
// and only while it observes the channel.
func TestTheObserverOpensItsAnswerOnce(t *testing.T) {
	a := assistants.NewAnswers(t)
	m := a.Post(t, a.Ada, a.General, "Who has the keys?", uuid.UUID{})
	if _, err := a.Writing.ObserveAnswer(a.As(a.Bot), m.ID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("not observing: %v", err)
	}
	if _, err := a.SetMode(a.WorkspaceAdmin(t), chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.Bot}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Writing.ObserveAnswer(a.Bob, m.ID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("someone else: %v", err)
	}
	reply, err := a.Writing.ObserveAnswer(a.As(a.Bot), m.ID)
	if err != nil || reply.ThreadRootID != m.ID || reply.Answer.For != a.AdaID || reply.Answer.State != chat.AnswerQueued {
		t.Fatalf("%+v, %v", reply, err)
	}
	if jobs := a.Store.Jobs(); len(jobs) != 1 || jobs[0].Asked != chat.AskedByObserver || jobs[0].RequestedBy != a.AdaID {
		t.Errorf("jobs %+v", jobs)
	}
	if _, err := a.Writing.ObserveAnswer(a.As(a.Bot), m.ID); !errors.Is(err, chat.ErrAnsweredOnce) {
		t.Errorf("again: %v", err)
	}
}

// The observer answers no system line: "Ada added Bob" asks nothing.
func TestTheObserverAnswersNoSystemLine(t *testing.T) {
	a := assistants.NewAnswers(t)
	if _, err := a.SetMode(a.WorkspaceAdmin(t), chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.Bot}); err != nil {
		t.Fatal(err)
	}
	page, err := a.History.Messages(a.Ada, a.General, uuid.UUID{}, 10)
	if err != nil || len(page.Items) == 0 || page.Items[0].System == nil {
		t.Fatalf("the lines of general: %+v, %v", page.Items, err)
	}
	if _, err := a.Writing.ObserveAnswer(a.As(a.Bot), page.Items[0].ID); !errors.Is(err, chat.ErrSystemMessage) || len(a.Store.Jobs()) != 0 {
		t.Errorf("observing a line: %v", err)
	}
}

// With the mode off no assistant answers, and the author learns why.
func TestWithTheModeOffAMentionAsksNoAssistant(t *testing.T) {
	a := assistants.NewAnswers(t)
	if _, err := a.SetMode(a.WorkspaceAdmin(t), chat.AssistantSetting{Mode: chat.AssistantOff}); err != nil {
		t.Fatal(err)
	}
	m := a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" hi", uuid.UUID{})
	if !slices.Equal(m.NotAsked, []chat.NotAsked{{AssistantID: a.Bot, Reason: chat.NotAskedOff}}) || len(a.Store.Jobs()) != 0 {
		t.Errorf("not asked %+v", m.NotAsked)
	}
	if _, err := a.Writing.Ask(a.Ada, m.ID, a.Bot); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("asking again: %v", err)
	}
}

// Removing the observer from the channel ends observe mode, so the
// channel never shows an assistant reading that cannot.
func TestRemovingTheObserverEndsObserveMode(t *testing.T) {
	a := assistants.NewAnswers(t)
	if _, err := a.SetMode(a.WorkspaceAdmin(t), chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.Bot}); err != nil {
		t.Fatal(err)
	}
	if err := a.Channels.RemoveMember(a.Ada, a.General, a.Bot); err != nil {
		t.Fatal(err)
	}
	if c, _ := a.Service.Channel(a.Ada, a.General); c.AssistantMode != chat.AssistantMention || c.ObserverID != (uuid.UUID{}) {
		t.Errorf("after the removal: %+v", c.Channel)
	}
}

// The observer asks for itself, not with the author's access: the port
// hears of the author neither as a member, nor as a guest, nor what they
// read, since the observer's membership says nothing of theirs. Today the
// port decides the observer, a member, before it reads the asker; this
// keeps chat.Invoke true for a port or a path that reads it.
func TestTheObserverTellsThePortNothingOfTheAuthorsAccess(t *testing.T) {
	a := assistants.NewAnswers(t)
	m := a.Post(t, a.Ada, a.General, "Who has the keys?", uuid.UUID{})
	if _, err := a.SetMode(a.WorkspaceAdmin(t), chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.Bot}); err != nil {
		t.Fatal(err)
	}
	before := len(a.Invocations.Calls)

	_, err := a.Writing.ObserveAnswer(a.As(a.Bot), m.ID)
	if err != nil {
		t.Fatal(err)
	}
	calls := a.Invocations.Calls[before:]
	if len(calls) != 1 || calls[0].AskerID != a.AdaID || calls[0].AskerMember || calls[0].AskerGuest || calls[0].AskerReads.Reach != "" {
		t.Errorf("the port was told %+v", calls)
	}
}
