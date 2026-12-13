// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"errors"
	"maps"
	"testing"
	"uuid"

	rhooutbox "github.com/bds421/rho-kit/infra/v2/outbox"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/app/idempotency"
	"github.com/data-insights-ai/aiyori/internal/chat"
	chatpostgres "github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/realtime"
)

// disabledEntry is account.disabled of user on its canonical topic.
func disabledEntry(t *testing.T, user uuid.UUID) rhooutbox.Entry {
	t.Helper()
	payload, err := identity.Event{Type: identity.AccountDisabled, Topic: identity.UserTopic(user), UserID: user}.Payload()
	if err != nil {
		t.Fatal(err)
	}
	return rhooutbox.Entry{Topic: "realtime", RoutingKey: identity.UserTopic(user), MessageType: string(identity.AccountDisabled), Payload: payload}
}

// listening are two modules that hear account.disabled, and one that
// hears nothing.
func listening(first, second module.Hear) []module.Built {
	return []module.Built{
		{Name: "first", Hears: map[module.CoreEvent]module.Hear{module.CoreEvent(identity.AccountDisabled): first}},
		{Name: "second", Hears: map[module.CoreEvent]module.Hear{module.CoreEvent(identity.AccountDisabled): second}},
		{Name: "deaf"},
	}
}

// The relay hands the modules what they hear as jobs: one per module, on
// its own queue, unique by entry and module, from the canonical copy only.
func TestTheRelayInsertsAJobPerModuleThatHears(t *testing.T) {
	t.Parallel()
	hear := func(context.Context, []byte) error { return nil }
	heard := &hearings{}
	jobs := heard.listen(listening(hear, hear))
	if len(jobs) != 2 || jobs[0].Queue != "heard_first" || jobs[1].Queue != "heard_second" {
		t.Fatalf("queues %+v", jobs)
	}
	entry := disabledEntry(t, uuid.NewV7())
	queues := map[string]bool{}
	for _, p := range heard.params(entry) {
		args, ok := p.Args.(heardArgs)
		queues[p.InsertOpts.Queue] = ok && p.InsertOpts.UniqueOpts.ByArgs && args.EventID == uuid.UUID(entry.ID) && string(args.Payload) == string(entry.Payload)
	}
	if len(queues) != 2 || !queues["heard_first"] || !queues["heard_second"] {
		t.Errorf("jobs by queue %v", queues)
	}
	entry.RoutingKey = identity.DirectoryTopic // not the canonical copy
	if params := heard.params(entry); len(params) != 0 {
		t.Errorf("a copy made jobs: %+v", params)
	}
}

// Should the insert fail, the core has reacted and the relay keeps the
// entry, to send it again.
func TestAFailedInsertKeepsTheEntry(t *testing.T) {
	t.Parallel()
	var ended uuid.UUID
	p := realtime.Publisher{
		Node: quietNode{}, Disabled: func(_ context.Context, id uuid.UUID) error { ended = id; return nil },
		Hand: func(context.Context, rhooutbox.Entry) error { return errors.New("database down") },
	}
	user := uuid.NewV7()
	if err := p.Publish(t.Context(), disabledEntry(t, user)); err == nil || ended != user {
		t.Errorf("a failed insert: %v, the core reacted for %v", err, ended)
	}
}

// Each module's job runs its own handler: a failing one returns its error,
// which has River try that job again later, while the other module's job
// is done.
func TestAFailingModulesJobLeavesTheOthersDone(t *testing.T) {
	t.Parallel()
	healthy := 0
	heard := &hearings{}
	heard.listen(listening(
		func(context.Context, []byte) error { return errors.New("down") },
		func(context.Context, []byte) error { healthy++; return nil },
	))
	w := &heardWorker{hears: heard.hears}
	job := func(m string) *river.Job[heardArgs] {
		return &river.Job[heardArgs]{Args: heardArgs{Module: m, Event: string(identity.AccountDisabled)}}
	}
	if err := w.Work(t.Context(), job("first")); err == nil {
		t.Error("the failing module's job succeeded")
	}
	if err := w.Work(t.Context(), job("second")); err != nil || healthy != 1 {
		t.Errorf("the healthy module's job: %v, ran %d", err, healthy)
	}
	if _, canceled := errors.AsType[*river.JobCancelError](w.Work(t.Context(), job("gone"))); !canceled {
		t.Error("the job of a module no longer listed is not canceled")
	}
}

// A module event emitted for the modules alone (identity.ServerTopic) is
// handed to the module that hears it from that copy, though no browser
// gets it.
func TestAServerOnlyEventIsHeard(t *testing.T) {
	t.Parallel()
	hear := func(context.Context, []byte) error { return nil }
	heard := &hearings{}
	heard.listen([]module.Built{
		{Name: "emitter", Emits: map[module.CoreEvent]string{"thing.removed": identity.ServerTopic}},
		{Name: "listener", Hears: map[module.CoreEvent]module.Hear{"thing.removed": hear}},
	})
	entry := rhooutbox.Entry{Topic: "realtime", RoutingKey: identity.ServerTopic, MessageType: "thing.removed", Payload: []byte(`{}`)}
	if params := heard.params(entry); len(params) != 1 || params[0].InsertOpts.Queue != "heard_listener" {
		t.Errorf("jobs %+v", params)
	}
}

// keptHeard records what the kept answers heard.
type keptHeard struct {
	edited, forgot, expired []uuid.UUID
}

func (k *keptHeard) Edited(_ context.Context, m uuid.UUID) error {
	k.edited = append(k.edited, m)
	return nil
}

func (k *keptHeard) Forget(_ context.Context, m uuid.UUID) error {
	k.forgot = append(k.forgot, m)
	return nil
}

func (k *keptHeard) Expired(_ context.Context, c uuid.UUID) error {
	k.expired = append(k.expired, c)
	return nil
}

// entries are the canonical copy of e and one that is not.
func entries(t *testing.T, e chat.Event) []rhooutbox.Entry {
	t.Helper()
	payload, err := e.Payload()
	if err != nil {
		t.Fatal(err)
	}
	canonical := rhooutbox.Entry{Topic: "realtime", RoutingKey: chat.ChannelTopic(e.ChannelID),
		MessageType: string(e.Type), Payload: payload}
	copied := canonical
	copied.RoutingKey = identity.UserTopic(uuid.NewV7())
	return []rhooutbox.Entry{canonical, copied}
}

// An edited or deleted message replaces its kept answers at once, from its
// canonical copy only; other events change nothing.
func TestAnEditedOrDeletedMessageReplacesItsKeptAnswers(t *testing.T) {
	t.Parallel()
	answers := &keptHeard{}
	heard := &hearings{kept: answers}
	edited, deleted := chat.Message{ID: uuid.NewV7(), ChannelID: uuid.NewV7()}, chat.Message{ID: uuid.NewV7(), ChannelID: uuid.NewV7()}
	for _, e := range []chat.Event{
		chat.MessageEvent(chat.MessageEdited, edited),
		chat.MessageEvent(chat.MessageDeleted, deleted),
		chat.MessageEvent(chat.MessagePinned, edited),
	} {
		for _, entry := range entries(t, e) {
			if err := heard.hand(t.Context(), entry); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(answers.edited) != 1 || answers.edited[0] != edited.ID || len(answers.forgot) != 1 || answers.forgot[0] != deleted.ID {
		t.Errorf("heard %+v", answers)
	}
}

// Retention's messages.expired makes one job for the channel's kept
// answers, from its canonical copy only, which the relay does not wait
// for; the job checks that channel's.
func TestExpiredMessagesQueueACheckOfTheirChannelsKeptAnswers(t *testing.T) {
	t.Parallel()
	answers := &keptHeard{}
	heard := &hearings{kept: answers}
	channel := uuid.NewV7()
	all := entries(t, chat.ChannelEvent(chat.MessagesExpired, channel))
	jobs := heard.expired(all[0])
	if len(jobs) != 1 || jobs[0].InsertOpts.Queue != idempotency.Queue || len(heard.expired(all[1])) != 0 {
		t.Fatalf("jobs %+v", jobs)
	}
	args, ok := jobs[0].Args.(idempotency.ExpiredArgs)
	if !ok || args.Channel != channel {
		t.Fatalf("args %+v", jobs[0].Args)
	}
	queue := heard.listen(nil)
	if len(queue) != 1 || queue[0].Queue != idempotency.Queue {
		t.Fatalf("queues %+v", queue)
	}
	err := (&idempotency.ExpiredWorker{Expired: answers.Expired}).Work(t.Context(), &river.Job[idempotency.ExpiredArgs]{Args: args})
	if err != nil || len(answers.expired) != 1 || answers.expired[0] != channel {
		t.Errorf("checked %v, %v", answers.expired, err)
	}
	if len((&hearings{}).expired(all[0])) != 0 {
		t.Error("a role without kept answers queues a check")
	}
}

// A message the store no longer has is gone, as one deleted is; an edited
// one is edited.
func TestKeptAnswersLearnWhatBecameOfTheirMessages(t *testing.T) {
	t.Parallel()
	same, edited, deleted, expired := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	got := messageChanges([]uuid.UUID{same, edited, deleted, expired}, []chatpostgres.MessageState{
		{ID: same}, {ID: edited, Edited: true}, {ID: deleted, Edited: true, Deleted: true},
	})
	want := map[uuid.UUID]idempotency.Change{
		same: idempotency.Unchanged, edited: idempotency.Edited, deleted: idempotency.Deleted, expired: idempotency.Deleted,
	}
	if !maps.Equal(got, want) {
		t.Errorf("changes %v, want %v", got, want)
	}
}
