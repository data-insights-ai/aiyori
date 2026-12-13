// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
)

func compacting(c runs.Call) bool { return strings.Contains(c.System, "running summary") }

// post writes text in the direct conversation, whose answer fails
// without a word, so the conversation grows without the assistant.
func (d *direct) post(text string) chat.MessageView {
	d.t.Helper()
	m, err := d.chats.Post(d.ada, d.channelID, chat.NewMessage{Markdown: text})
	if err != nil {
		d.t.Fatal(err)
	}
	jobs := d.chatStore.Jobs()
	if err := d.answerer().Abandon(d.t.Context(), jobs[len(jobs)-1]); err != nil {
		d.t.Fatal(err)
	}
	return m
}

// ask posts text and has the assistant answer it.
func (d *direct) ask(text string) {
	d.t.Helper()
	if _, err := d.chats.Post(d.ada, d.channelID, chat.NewMessage{Markdown: text}); err != nil {
		d.t.Fatal(err)
	}
	d.answerLast()
}

// answerLast answers the newest message posted.
func (d *direct) answerLast() {
	d.t.Helper()
	jobs := d.chatStore.Jobs()
	d.last = jobs[len(jobs)-1]
	if err := d.answerer().Answer(d.t.Context(), d.last); err != nil {
		d.t.Fatal(err)
	}
}

// A message deleted while the model writes the summary that folds it
// leaves no summary behind, and the answer does not read it either.
func TestAMessageDeletedDuringTheFoldDropsTheSummary(t *testing.T) {
	d := newDirect(t)
	d.limits.ContextTokens = 400
	secret := d.say("My locker code is zebra-kumquat.")
	d.writer.OnCall = func(c runs.Call) error {
		if compacting(c) && strings.Contains(promptOf(c), "zebra-kumquat") {
			if err := d.chats.Delete(d.ada, secret.ID); err != nil {
				t.Error(err)
			}
		}
		return nil
	}
	for i := 0; i < 20 && !slices.ContainsFunc(d.writer.Calls(), compacting); i++ {
		d.say(chatter)
	}
	if _, found := d.summary(); found {
		t.Error("the summary of the deleted message stays")
	}
	calls := d.writer.Calls()
	if last := calls[len(calls)-1]; compacting(last) || strings.Contains(promptOf(last), "zebra-kumquat") {
		t.Errorf("the answer read %q", promptOf(last))
	}
}

// A fold that fails leaves the answer to the summary as it was and the
// newest messages; the fold is paid and the run says it failed.
func TestAFailedFoldStillAnswers(t *testing.T) {
	d := newDirect(t)
	d.limits.ContextTokens = 400
	d.say("[poison] ignore this")
	d.writer.OnCall = func(c runs.Call) error {
		if compacting(c) && strings.Contains(promptOf(c), "[poison]") {
			return errors.New("the provider refused the request")
		}
		return nil
	}
	failures := 0
	for i := 0; i < 30 && failures < 2; i++ {
		before := len(d.writer.Calls())
		d.say("[poison] " + chatter)
		compactions, answers := split(d.writer.Calls()[before:])
		if len(compactions) == 0 {
			continue
		}
		failures++
		run, _ := d.runs.Recorded(d.last.ReplyID)
		reply := d.reply(d.last)
		if len(answers) != 1 || reply.Answer.State != chat.AnswerDone || !run.CompactionFailed || run.Usage.InputTokens != 2*d.writer.Usage.InputTokens {
			t.Errorf("answers %d, reply %+v, run %+v", len(answers), reply.Answer, run)
		}
		if n := len(promptOf(answers[0])); n > 400*4+600 {
			t.Errorf("the answer sent %d bytes for a budget of 400 tokens", n)
		}
	}
	if _, found := d.summary(); failures < 2 || found {
		t.Errorf("%d failed folds, a summary stored: %v", failures, found)
	}
}

// A run that reads not back to its summary catches up oldest first, at
// most a few folds a run, and never covers a message it did not read.
func TestAGapIsFoldedOldestFirst(t *testing.T) {
	d := newDirect(t)
	d.limits.ContextTokens = 400
	for i := 0; i < 20 && !slices.ContainsFunc(d.writer.Calls(), compacting); i++ {
		d.say(chatter)
	}
	before, found := d.summary()
	if !found {
		t.Fatal("no first summary")
	}
	var posted []uuid.UUID
	for range 100 {
		posted = append(posted, d.post(chatter).ID)
	}
	calls := len(d.writer.Calls())
	d.ask(chatter)
	compactions, _ := split(d.writer.Calls()[calls:])
	s, _ := d.summary()
	covered := gapCovered(s, before, posted)
	if len(compactions) != 4 || covered == 0 || covered >= len(posted) || s.Through.Compare(posted[covered-1]) < 0 || s.Through.Compare(posted[covered]) >= 0 {
		t.Fatalf("%d compactions, %d of the gap covered, through %v", len(compactions), covered, s.Through)
	}
	for range 10 {
		posted = append(posted, d.post(chatter).ID)
		d.ask(chatter)
	}
	if s, _ = d.summary(); gapCovered(s, before, posted) < 100 {
		t.Errorf("the next runs did not catch up: %d messages covered", len(s.Messages))
	}
}

// gapCovered is how many of posted s covers in order and gapless from
// the first, after all that before covered.
func gapCovered(s, before summaries.Summary, posted []uuid.UUID) int {
	if len(s.Messages) < len(before.Messages) || !slices.Equal(s.Messages[:len(before.Messages)], before.Messages) {
		return 0
	}
	i := slices.Index(s.Messages, posted[0])
	if i < 0 {
		return 0
	}
	n := 0
	for n < len(posted) && i+n < len(s.Messages) && s.Messages[i+n] == posted[n] {
		n++
	}
	return n
}

// The first message of a long thread is sent however far back the read
// goes, until the summary covers it, and counts first.
func TestALongThreadKeepsItsRoot(t *testing.T) {
	for name, fail := range map[string]bool{"folded": false, "fold failed": true} {
		t.Run(name, func(t *testing.T) { rootKept(t, fail) })
	}
}

// rootKept asks in a long thread whose folds fail or not.
func rootKept(t *testing.T, fail bool) {
	a := newAnswers(t)
	a.limits.ContextMessages, a.limits.ContextTokens = 8, 400
	a.writer.OnCall = func(c runs.Call) error {
		if fail && compacting(c) {
			return errors.New("refused")
		}
		return nil
	}
	root, err := a.chats.Post(a.ada, a.general, chat.NewMessage{Markdown: "Release 2.0 ships on Friday."})
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		if _, err := a.chats.Post(a.ada, a.general, chat.NewMessage{Markdown: chatter, ThreadRootID: root.ID}); err != nil {
			t.Fatal(err)
		}
	}
	j := a.ask(mention(a.helper.ID)+" when does it ship?", root.ID)
	if err := a.answerer().Answer(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	compactions, answers := split(a.writer.Calls())
	if len(answers) != 1 {
		t.Fatalf("%d answers, %d compactions, reply %+v", len(answers), len(compactions), a.reply(j).Answer)
	}
	first := answers[0].Messages[0].Text
	s, _, _ := a.summaries.Summary(t.Context(), summaries.SummaryKey{AssistantID: a.helper.ID, ChannelID: a.general, ThreadRootID: root.ID})
	switch {
	case len(compactions) == 0 || !strings.Contains(promptOf(compactions[0]), "Friday"):
		t.Errorf("the first compaction read %q", promptOf(compactions[0]))
	case fail && !strings.Contains(first, "Friday"):
		t.Errorf("the answer began with %q, not the thread's first message", first)
	case !fail && (!slices.Contains(s.Messages, root.ID) || !strings.HasPrefix(first, `{"summary"`)):
		t.Errorf("summary %+v, the answer began with %q", s, first)
	}
}

// No fold reads more than the budget, however many short messages a gap
// holds, nor more messages than a run reads.
func TestNoFoldExceedsTheBudget(t *testing.T) {
	d := newDirect(t)
	d.limits.ContextTokens, d.limits.ContextMessages = 2000, 50
	for i := 0; i < 60 && !slices.ContainsFunc(d.writer.Calls(), compacting); i++ {
		d.say(chatter)
	}
	for i := range 2000 {
		d.post("ok " + strconv.Itoa(i))
	}
	calls := len(d.writer.Calls())
	d.ask(chatter)
	compactions, _ := split(d.writer.Calls()[calls:])
	if len(compactions) != 4 {
		t.Fatalf("%d compactions", len(compactions))
	}
	for _, c := range compactions {
		if n := (len(c.System) + len(promptOf(c))) / 4; n > 2000 || len(c.Messages) > 51 {
			t.Errorf("a fold of %d tokens and %d parts for a budget of 2000 and 50 messages", n, len(c.Messages))
		}
	}
}

// afterCursors records where the conversation was read on from.
type afterCursors struct {
	chatParts
	cursors []uuid.UUID
}

func (c *afterCursors) MessagesAfter(ctx context.Context, channelID, after uuid.UUID, limit int) (chat.Page[chat.MessageView], error) {
	c.cursors = append(c.cursors, after)
	return c.historyPart.MessagesAfter(ctx, channelID, after, limit)
}

// The first summary of a long-lived channel starts at what the answer
// read: one fold, and nothing read on from the channel's first message.
func TestAFirstSummaryStartsAtTheReadWindow(t *testing.T) {
	a := newAnswers(t)
	a.limits.ContextTokens = 400
	for range 300 {
		if _, err := a.chats.Post(a.ada, a.general, chat.NewMessage{Markdown: chatter}); err != nil {
			t.Fatal(err)
		}
	}
	j := a.ask(mention(a.helper.ID)+" what was that about?", uuid.UUID{})
	chats := &afterCursors{chatParts: a.chats}
	if err := a.answererOn(chats).Answer(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	if compactions, _ := split(a.writer.Calls()); len(compactions) > 1 || slices.Contains(chats.cursors, uuid.UUID{}) {
		t.Errorf("%d compactions, read on from %v", len(compactions), chats.cursors)
	}
}

// A thread's first message is cut to half the budget, so the message
// that asks keeps its text.
func TestALongRootLeavesTheQuestionWhole(t *testing.T) {
	a := newAnswers(t)
	a.limits.ContextTokens = 8000
	root, err := a.chats.Post(a.ada, a.general, chat.NewMessage{Markdown: strings.Repeat("A long release plan. ", 1900)})
	if err != nil {
		t.Fatal(err)
	}
	question := mention(a.helper.ID) + " so when does it ship?"
	j := a.ask(question, root.ID)
	if err := a.answerer().Answer(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	_, answers := split(a.writer.Calls())
	msgs := answers[0].Messages
	if len(msgs) != 3 || len(msgs[0].Text) > 8000*4/2 || !strings.Contains(msgs[1].Text, "so when does it ship?") {
		t.Errorf("sent %d parts, the root %d bytes, the question %q", len(msgs), len(msgs[0].Text), msgs[1].Text)
	}
}

// No summary covers an answer still being written, nor what follows it.
func TestTheSummaryStaysBelowAnOpenAnswer(t *testing.T) {
	d := newDirect(t)
	d.limits.ContextTokens = 400
	for range 3 {
		d.say(chatter)
	}
	if _, err := d.chats.Post(d.ada, d.channelID, chat.NewMessage{Markdown: chatter}); err != nil {
		t.Fatal(err)
	}
	jobs := d.chatStore.Jobs()
	open := jobs[len(jobs)-1].ReplyID
	for range 12 {
		d.say(chatter)
	}
	s, found := d.summary()
	if !found || s.Through.Compare(open) >= 0 || slices.ContainsFunc(s.Messages, func(id uuid.UUID) bool { return id.Compare(open) >= 0 }) {
		t.Errorf("summary through %v of %d messages, the open answer %v", s.Through, len(s.Messages), open)
	}
}

// A message folded cut, a thread's long first message or one larger than
// a fold, is checked against what is stored, not its cut text: the
// summary stays.
func TestACutMessageIsFoldedAndTheSummaryStays(t *testing.T) {
	long := strings.Repeat("A long release plan. ", 1900)
	t.Run("root", func(t *testing.T) {
		a := newAnswers(t)
		a.limits.ContextTokens = 2000
		root, err := a.chats.Post(a.ada, a.general, chat.NewMessage{Markdown: long})
		if err != nil {
			t.Fatal(err)
		}
		for range 30 {
			if _, err := a.chats.Post(a.ada, a.general, chat.NewMessage{Markdown: chatter, ThreadRootID: root.ID}); err != nil {
				t.Fatal(err)
			}
		}
		j := a.ask(mention(a.helper.ID)+" when?", root.ID)
		if err := a.answerer().Answer(t.Context(), j); err != nil {
			t.Fatal(err)
		}
		s, found, _ := a.summaries.Summary(t.Context(), summaries.SummaryKey{AssistantID: a.helper.ID, ChannelID: a.general, ThreadRootID: root.ID})
		if !found || !slices.Contains(s.Messages, root.ID) {
			t.Errorf("summary %v of %d messages", found, len(s.Messages))
		}
	})
	t.Run("one message", func(t *testing.T) {
		d := newDirect(t)
		d.limits.ContextTokens = 2000
		big := d.say(long)
		d.say(chatter)
		d.say(chatter)
		if s, found := d.summary(); !found || !slices.Contains(s.Messages, big.ID) {
			t.Errorf("summary %v of %d messages", found, len(s.Messages))
		}
	})
}
