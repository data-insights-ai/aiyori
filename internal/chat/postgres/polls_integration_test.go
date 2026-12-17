// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// pollWorld is a channel of ada, bob and cyd that a hold covers, on the
// real schema as the app login, with a clock the test moves.
type pollWorld struct {
	store         *postgres.Store
	service       *chat.Service
	posts         *messages.Service
	buttons       *forms.Service
	round         *polls.Service
	kept          *records.Service
	holds         *chattest.HeldNow
	hold          chat.Hold
	now           *time.Time
	ada, bob, cyd uuid.UUID
	channel       uuid.UUID
}

func newPollWorld(t *testing.T) *pollWorld {
	pool, _ := testdb.New(t)
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	w := &pollWorld{now: &now, ada: uuid.NewV7(), bob: uuid.NewV7(), cyd: uuid.NewV7(), holds: &chattest.HeldNow{}}
	w.store = postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	w.service = chat.NewService(w.store, chattest.Accounts{w.ada: true, w.bob: true, w.cyd: true}, membackend.New(),
		chat.WithClock(func() time.Time { return *w.now }))
	w.service.SetHolds(w.holds)
	rooms := channels.New(w.service, w.store)
	w.posts, w.buttons, w.round, w.kept = messages.New(w.service, w.store), forms.New(w.service, w.store),
		polls.New(w.service, w.store), records.New(w.service, w.store)
	c := must(rooms.CreateChannel(w.as(w.ada), channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)
	for _, id := range []uuid.UUID{w.bob, w.cyd} {
		if _, err := rooms.Join(w.as(id), c.ID); err != nil {
			t.Fatal(err)
		}
	}
	w.channel = c.ID
	w.hold = chat.Hold{ID: uuid.NewV7(), Channels: []uuid.UUID{c.ID}}
	w.holds.Now = chat.Held{w.hold}
	return w
}

func (w *pollWorld) as(id uuid.UUID) context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: identity.RoleMember})
}

// vote votes as bob.
func (w *pollWorld) vote(t *testing.T, m chat.MessageView, replace bool, values ...string) {
	t.Helper()
	_, err := w.buttons.Answer(w.as(w.bob), m.ID, chat.Answering{
		Action: chat.PollAction, Values: map[string]rich.FieldValue{chat.PollField: {Selected: values}}, Replace: replace,
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Votes are counted from the answers, and a replaced one stays for the
// hold until it is released.
func TestPollVotesAgainstPostgreSQL(t *testing.T) {
	w := newPollWorld(t)
	m := must(w.posts.Post(w.as(w.ada), w.channel, chat.NewMessage{Markdown: "Lunch?", Poll: &chat.NewPoll{
		Options: []string{"Pizza", "Sushi", "Salad"}, Multiple: true,
	}}))(t)
	w.vote(t, m, false, "1", "2")
	*w.now = w.now.Add(time.Minute)
	w.vote(t, m, true, "3")
	seen := must(w.service.Message(w.as(w.cyd), m.ID))(t)
	p := seen.Interaction.Poll
	if p == nil || p.Voters != 1 || p.Options[0].Votes != 0 || p.Options[2].Votes != 1 || !p.Multiple || !seen.Interaction.CanAnswer {
		t.Fatalf("cyd sees %+v", seen.Interaction)
	}
	if answers := heldAnswers(t, w.kept, w.hold, m); len(answers) != 2 || !answers[0].ReplacedAt.Equal(*w.now) || !answers[1].ReplacedAt.IsZero() {
		t.Errorf("the hold keeps %+v, want the replaced vote and the current one", answers)
	}
	w.holds.Now = nil
	if _, err := w.kept.ReleaseUnheld(context.Background()); err != nil {
		t.Fatal(err)
	}
	parts := must(w.store.HeldPartsOf(context.Background(), []uuid.UUID{m.ID}))(t)
	if len(parts.Answers[m.ID]) != 0 {
		t.Errorf("released %+v, want no replaced vote", parts.Answers)
	}
}

// A held poll deleted keeps its votes apart, the replaced ones among them,
// oldest first.
func TestAHeldDeletedPollKeepsItsVotesOldestFirst(t *testing.T) {
	w := newPollWorld(t)
	m := must(w.posts.Post(w.as(w.ada), w.channel, chat.NewMessage{Markdown: "Lunch?", Poll: &chat.NewPoll{
		Options: []string{"Pizza", "Sushi"},
	}}))(t)
	w.vote(t, m, false, "1")
	*w.now = w.now.Add(time.Minute)
	w.vote(t, m, true, "2")
	if err := w.posts.Delete(w.as(w.ada), m.ID); err != nil {
		t.Fatal(err)
	}
	parts := must(w.store.HeldPartsOf(context.Background(), []uuid.UUID{m.ID}))(t)
	answers := parts.Answers[m.ID]
	oldestFirst := slices.IsSortedFunc(answers, func(a, b chat.InteractionAnswer) int { return a.AnsweredAt.Compare(b.AnsweredAt) })
	if len(answers) != 2 || !oldestFirst || answers[0].ReplacedAt.IsZero() {
		t.Errorf("kept %+v, want the replaced vote, then the last one", answers)
	}
}

// The round reminds once, closes at the time once, and finds those who
// have not voted.
func TestThePollRoundAgainstPostgreSQL(t *testing.T) {
	w := newPollWorld(t)
	remind, closes := w.now.Add(time.Hour), w.now.Add(2*time.Hour)
	m := must(w.posts.Post(w.as(w.ada), w.channel, chat.NewMessage{Markdown: "Offsite?", Poll: &chat.NewPoll{
		Options: []string{"Yes", "No"}, RemindAt: &remind, ClosesAt: &closes,
	}}))(t)
	w.vote(t, m, false, "1")
	abstained := must(w.store.PollAbstainers(context.Background(), m.ID))(t)
	if !slices.Equal(abstained, sorted(w.ada, w.cyd)) {
		t.Errorf("abstainers %v, want ada and cyd", abstained)
	}
	// The reminder, the closing, then nothing more to do.
	for i, step := range []struct {
		at      time.Time
		settles int
	}{{remind, 1}, {closes, 1}, {closes, 0}} {
		*w.now = step.at
		n := must(w.round.Round(context.Background()))(t)
		if n != step.settles {
			t.Errorf("round %d settled %d, want %d", i, n, step.settles)
		}
	}
	if v := must(w.service.Message(w.as(w.bob), m.ID))(t); !v.Interaction.Closed() || v.Interaction.Poll.ClosedAt == nil {
		t.Errorf("closed %+v", v.Interaction)
	}
}

// heldAnswers are the answers hold's export has of m.
func heldAnswers(t *testing.T, kept *records.Service, hold chat.Hold, m chat.MessageView) []chat.InteractionAnswer {
	t.Helper()
	for hm, err := range kept.HeldMessages(context.Background(), hold, m.ChannelID) {
		if err != nil {
			t.Fatal(err)
		}
		if hm.ID == m.ID {
			return hm.Answers
		}
	}
	return nil
}
