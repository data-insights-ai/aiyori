// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package callquestion_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/callquestion"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// messages are the questions posted, by id.
type messages map[uuid.UUID]*chat.MessageView

func (m messages) read(id uuid.UUID) (*chat.MessageView, error) { return m[id], nil }

// ask is a question as it stands: closed at closed, unless that is zero,
// with that many answers.
func ask(closed time.Time, answers int) *chat.MessageView {
	i := &chat.InteractionView{Answers: chat.AnswerSummary{Count: answers}}
	if !closed.IsZero() {
		i.ClosedAt = &closed
	}
	return &chat.MessageView{Interaction: i}
}

var (
	asked = time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	hour  = asked.Add(time.Hour)
	never = time.Time{}
)

func question() callquestion.Question {
	return callquestion.Question{Effect: uuid.NewV7(), Digest: "one", Who: uuid.NewV7()}
}

// wantAsked checks which message asks q at now; zero for none.
func wantAsked(t *testing.T, what string, q callquestion.Question, noted []uuid.UUID, posted messages, now time.Time, want uuid.UUID) {
	t.Helper()
	got, err := q.Asked(noted, posted.read, now)
	if err != nil || got != want {
		t.Errorf("%s: %v %v, want %v", what, got, err, want)
	}
}

// A new message is of the time it is posted at, and what is behind it is
// its question's own.
func TestANewQuestionIsOfItsTime(t *testing.T) {
	q := question()
	first, again := q.NewID(asked), q.NewID(hour)
	if again.Compare(first) <= 0 || !(workflows.Asked{MessageID: first}).SameQuestion(again) {
		t.Errorf("asked %v, an hour later %v", first, again)
	}
	for name, other := range map[string]callquestion.Question{
		"digest": {Effect: q.Effect, Digest: "two", Who: q.Who}, "person": {Effect: q.Effect, Digest: "one", Who: uuid.NewV7()},
		"effect": {Effect: uuid.NewV7(), Digest: "one", Who: q.Who},
	} {
		if (workflows.Asked{MessageID: first}).SameQuestion(other.NewID(asked)) {
			t.Errorf("another %s is the same question", name)
		}
	}
}

// Of the messages the run noted the question's own asks it, open or
// answered, however long ago; one closed without an answer, gone or never
// posted does not.
func TestTheNotedMessageAsks(t *testing.T) {
	q, other := question(), question()
	first := q.NewID(asked)
	noted := []uuid.UUID{other.NewID(asked), first}
	wantAsked(t, "nothing noted", q, nil, messages{first: ask(never, 0)}, hour, uuid.UUID{})
	wantAsked(t, "another's noted", q, noted[:1], messages{noted[0]: ask(never, 0)}, hour, uuid.UUID{})
	wantAsked(t, "open", q, noted, messages{first: ask(never, 0)}, hour, first)
	wantAsked(t, "answered", q, noted, messages{first: ask(hour, 1)}, hour, first)
	wantAsked(t, "deleted by a person", q, noted, messages{first: {}}, hour, first)
	wantAsked(t, "closed without an answer", q, noted, messages{first: ask(hour, 0)}, hour, uuid.UUID{})
	wantAsked(t, "about to be posted", q, noted, messages{}, asked.Add(callquestion.Posting/2), first)
	wantAsked(t, "gone, or its job lost", q, noted, messages{}, hour, uuid.UUID{})
}

// A question of 0.6.1, whose id is a hash alone, stays the one that asks
// after the update, also where the run dropped its note of an answered one.
func TestAQuestionOfAnEarlierReleaseIsKept(t *testing.T) {
	q := question()
	old := notify.DerivedID(q.Effect, "workflows.callQuestion:one:0", q.Who)
	second := notify.DerivedID(q.Effect, "workflows.callQuestion:one:1", q.Who)
	wantAsked(t, "open", q, []uuid.UUID{old}, messages{old: ask(never, 0)}, hour, old)
	wantAsked(t, "answered", q, nil, messages{old: ask(hour, 1)}, hour, old)
	wantAsked(t, "about to be posted", q, []uuid.UUID{old}, messages{}, hour, old)
	wantAsked(t, "asked again", q, []uuid.UUID{second}, messages{old: ask(hour, 0), second: ask(never, 0)}, hour, second)
	wantAsked(t, "closed without an answer", q, nil, messages{old: ask(hour, 0)}, hour, uuid.UUID{})
}

func TestAnUnreadableQuestionIsNoNewOne(t *testing.T) {
	away := errors.New("connection lost")
	read := func(uuid.UUID) (*chat.MessageView, error) { return nil, away }
	if _, err := question().Asked(nil, read, asked); !errors.Is(err, away) {
		t.Errorf("got %v", err)
	}
}
