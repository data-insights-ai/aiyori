// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
)

// direct is ada's direct conversation with her own assistant, which
// answers each message she writes there.
type direct struct {
	*rig
	assistantID uuid.UUID
	channelID   uuid.UUID
	last        chat.AnswerJob // the job of the newest answer
}

func newDirect(t *testing.T) *direct {
	t.Helper()
	a := newAnswers(t)
	mine := a.create(a.ada, assistant.OwnerMe, "Mine")
	c, err := a.chats.OpenDirect(a.ada, []uuid.UUID{mine.ID})
	if err != nil {
		t.Fatal(err)
	}
	return &direct{rig: a, assistantID: mine.ID, channelID: c.ID}
}

// say posts text and has the assistant answer it; it returns the message.
func (d *direct) say(text string) chat.MessageView {
	d.t.Helper()
	m, err := d.chats.Post(d.ada, d.channelID, chat.NewMessage{Markdown: text})
	if err != nil {
		d.t.Fatal(err)
	}
	jobs := d.chatStore.Jobs()
	d.last = jobs[len(jobs)-1]
	if err := d.answerer().Answer(d.t.Context(), d.last); err != nil {
		d.t.Fatal(err)
	}
	return m
}

func (d *direct) summary() (summaries.Summary, bool) {
	s, found, _ := d.summaries.Summary(d.t.Context(), summaries.SummaryKey{AssistantID: d.assistantID, ChannelID: d.channelID})
	return s, found
}

// compactions are the calls that wrote a summary, and answers the others.
func split(calls []runs.Call) (compactions, answers []runs.Call) {
	for _, c := range calls {
		if strings.Contains(c.System, "running summary") {
			compactions = append(compactions, c)
		} else {
			answers = append(answers, c)
		}
	}
	return compactions, answers
}

const chatter = "Some small talk to fill the conversation, nothing anyone needs to remember later on, really nothing at all."

// A conversation over its budget folds its older part into a stored
// summary, paid with the answer, and answers from the summary and the
// newest messages; the next compaction extends the summary.
func TestAConversationOverItsBudgetAnswersWithItsSummary(t *testing.T) {
	d := newDirect(t)
	d.limits.ContextTokens = 400
	first := d.say("My locker code is zebra-kumquat.")
	for range 9 {
		d.say(chatter)
	}
	compactions, answers := split(d.writer.Calls())
	if len(compactions) == 0 || !strings.Contains(promptOf(compactions[0]), "zebra-kumquat") {
		t.Fatalf("%d compactions of %d calls", len(compactions), len(d.writer.Calls()))
	}
	s, found := d.summary()
	if !found || s.Text != "Hello there." || s.PersonID != d.adaID || s.Messages[0] != first.ID {
		t.Fatalf("summary %+v", s)
	}
	last := answers[len(answers)-1]
	if !strings.HasPrefix(promptOf(last), `{"summary":"Hello there."}`) || strings.Contains(promptOf(last), "zebra-kumquat") || !last.Messages[0].Cache {
		t.Errorf("the answer after the compaction read %q", promptOf(last))
	}
	for range 9 {
		d.say(chatter)
	}
	compactions, _ = split(d.writer.Calls())
	if len(compactions) < 2 || !strings.HasPrefix(promptOf(compactions[1]), `{"summary":"Hello there."}`) ||
		strings.Contains(promptOf(compactions[1]), "zebra-kumquat") {
		t.Errorf("the second compaction read %q", promptOf(compactions[len(compactions)-1]))
	}
}

// The answer that compacts pays for the summary with its own call.
func TestTheCompactionIsPaidWithTheAnswer(t *testing.T) {
	d := newDirect(t)
	d.limits.ContextTokens = 400
	var compactions []runs.Call
	for i := 0; i < 20 && len(compactions) == 0; i++ {
		before := len(d.writer.Calls())
		d.say(chatter)
		compactions, _ = split(d.writer.Calls()[before:])
	}
	run, ok := d.runs.Recorded(d.last.ReplyID)
	if len(compactions) != 1 || !ok || run.Usage.CostUSD != 2*d.writer.Usage.CostUSD || run.Usage.InputTokens != 2*d.writer.Usage.InputTokens {
		t.Errorf("%d compactions, run %+v", len(compactions), run.Usage)
	}
}

// A deleted message leaves no summary that covers it: the next answer
// summarizes what remains, without it.
func TestADeletedMessageIsGoneFromTheSummary(t *testing.T) {
	d := newDirect(t)
	d.limits.ContextTokens = 400
	secret := d.say("My locker code is zebra-kumquat.")
	for range 9 {
		d.say(chatter)
	}
	if s, found := d.summary(); !found || s.Messages[0] != secret.ID {
		t.Fatalf("summary %+v", s)
	}
	if err := d.chats.Delete(d.ada, secret.ID); err != nil {
		t.Fatal(err)
	}
	// The outbox hands the deletion to the summaries (internal/app).
	if n, err := d.summaries.ForgetMessage(t.Context(), secret.ID); err != nil || n != 1 {
		t.Fatalf("forgot %d: %v", n, err)
	}
	before := len(d.writer.Calls())
	d.say(chatter)
	for _, c := range d.writer.Calls()[before:] {
		if strings.Contains(promptOf(c), "zebra-kumquat") {
			t.Errorf("a call after the deletion read %q", promptOf(c))
		}
	}
	if s, found := d.summary(); !found || len(s.Messages) == 0 || s.Messages[0] == secret.ID {
		t.Errorf("the summary was not made again without it: %+v", s)
	}
}

// The second answer of a conversation sends the first one's messages
// unchanged before its own, with the end of the previous turn and the
// newest message marked for the cache, so the provider reads that prefix
// from its cache. The people the messages name follow outside it.
func TestTheNextAnswerOnlyAppendsToTheCachedPrefix(t *testing.T) {
	d := newDirect(t)
	d.say("Hello")
	d.say("What can you do?")
	calls := d.writer.Calls()
	one, two := calls[0].Messages, calls[1].Messages
	if len(one) != 2 || len(two) != 4 || two[0].Text != one[0].Text || !strings.HasPrefix(two[3].Text, `{"people":`) ||
		!two[1].Own || two[1].Text != "Hello there." {
		t.Fatalf("first %+v, second %+v", one, two)
	}
	if !one[0].Cache || !two[1].Cache || !two[2].Cache || two[3].Cache || calls[1].Cache != runs.CacheHour {
		t.Errorf("breakpoints %+v, cache %q", two, calls[1].Cache)
	}
}

// A compaction the provider refused costs nothing: the answer goes on
// without it, and nobody pays for a call that did not run.
func TestARefusedCompactionCostsNothing(t *testing.T) {
	d := newDirect(t)
	d.limits.ContextTokens = 400
	d.writer.Usage, d.writer.Estimated = runs.Usage{}, runs.Usage{InputTokens: 900, CostUSD: 0.9}
	refused := 0
	d.writer.OnCall = func(c runs.Call) error {
		if compactions, _ := split([]runs.Call{c}); len(compactions) == 0 {
			return nil
		}
		refused++
		return assistant.ErrUnavailable
	}
	for i := 0; i < 20 && refused == 0; i++ {
		d.say(chatter)
	}
	run, ok := d.runs.Recorded(d.last.ReplyID)
	if refused == 0 || !ok || run.State != chat.AnswerDone || run.Usage.CostUSD != 0 {
		t.Errorf("%d refused, run %+v", refused, run)
	}
}

// A long backlog and a slow model: however many summaries an answer
// writes first, they and it end within the job's time, and what they
// cost is recorded.
func TestALongBacklogIsAnsweredWithinItsJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newDirect(t)
		d.limits.PerPersonPerHour = 100
		d.limits.ContextTokens = 400
		for range 8 {
			d.say(chatter)
		}
		if _, found := d.summary(); !found {
			t.Fatal("no summary")
		}
		d.limits.ContextTokens = 64_000 // many more messages before the next summary
		for range 30 {
			d.say(chatter)
		}
		d.limits.ContextTokens = 400
		before := len(d.writer.Calls())
		if _, err := d.chats.Post(d.ada, d.channelID, chat.NewMessage{Markdown: "What did we say?"}); err != nil {
			t.Fatal(err)
		}
		jobs := d.chatStore.Jobs()
		j := jobs[len(jobs)-1]
		// Each call takes three quarters of the time a run has.
		d.writer.Pieces = slices.Repeat([]string{"word "}, 90)
		d.writer.Each = func() { time.Sleep(d.limits.RunTimeout / 120) }
		// As River's job and PostgreSQL: nothing is written past its time.
		d.record = doneRuns{d.runs}
		answerer := d.answerer()
		ctx, cancel := context.WithTimeout(t.Context(), answerer.Timeout())
		defer cancel()
		if err := answerer.Answer(ctx, j); err != nil {
			t.Fatal(err)
		}
		compactions, answers := split(d.writer.Calls()[before:])
		run, ok := d.runs.Recorded(j.ReplyID)
		if got := d.reply(j).Answer; got.State != chat.AnswerDone || len(compactions) < 2 || len(answers) != 1 {
			t.Errorf("answer %+v after %d summaries and %d answers", got, len(compactions), len(answers))
		}
		if !ok || run.Usage.CostUSD < 2*d.writer.Usage.CostUSD {
			t.Errorf("run %+v", run)
		}
	})
}
