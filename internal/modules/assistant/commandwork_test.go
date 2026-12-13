// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// A /summarize 30d whose model writes for a minute, twice the request
// limit, answers at once with the answer's id; the text then reaches the
// caller in pieces, each told on the caller's topic alone and fetched,
// until it is complete. Nobody else reads it, and it is gone ten minutes
// after its last change.
func TestALongCommandAnswerStreamsToTheCallerAlone(t *testing.T) {
	a := newCommands(t)
	a.markDefault(a.admin, a.helper.ID, true)
	bob, bobID := a.bob()
	a.post(bob, a.general, "Release on Friday")
	pieces := []string{"The ", "release ", "is ", "on ", "Friday", "."}
	a.writer.Pieces = pieces
	a.writer.Each = func() { a.now = a.now.Add(10 * time.Second) }
	a.hold = true
	got, _, err := a.run(a.ada, a.general, module.SlashRun{Name: "summarize", Arguments: "30d"})
	if err != nil || got.Problem != "" || got.AnswerID == (uuid.UUID{}) {
		t.Fatalf("%+v, %v", got, err)
	}
	if answer, err := a.answerOf(a.ada, got); err != nil || answer.State != chat.AnswerWriting || answer.Markdown != "" {
		t.Errorf("at the response: %+v, %v", answer, err)
	}
	var seen []assistant.CommandAnswer
	a.live.Each = func(e assistanttest.Told) {
		answer, err := a.answerOf(a.ada, got)
		if err != nil || e.UserID != a.adaID || e.AnswerID != got.AnswerID {
			t.Errorf("told %+v: %+v, %v", e, answer, err)
		}
		if _, err := a.answerOf(bob, got); !errors.Is(err, assistant.ErrNotFound) {
			t.Errorf("bob reads it: %v", err)
		}
		seen = append(seen, answer)
	}
	start := a.now
	a.work()
	if a.now.Sub(start) <= 30*time.Second || len(seen) != len(pieces)+1 {
		t.Fatalf("%d events over %v", len(seen), a.now.Sub(start))
	}
	inPieces(t, seen, pieces)
	for _, e := range a.live.Told() {
		if e.UserID != a.adaID || e.UserID == bobID {
			t.Errorf("told %+v", e)
		}
	}
	if r, _ := a.runs.Recorded(got.AnswerID); r.State != chat.AnswerDone || r.Trigger != runs.TriggerCommand || r.Payer != runs.PayerPersonal {
		t.Errorf("run %+v", r)
	}
	a.now = a.now.Add(10*time.Minute - time.Second)
	if _, err := a.answerOf(a.ada, got); err != nil {
		t.Errorf("before its time: %v", err)
	}
	a.now = a.now.Add(time.Second)
	if _, err := a.answerOf(a.ada, got); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("after its time: %v", err)
	}
}

// inPieces checks that the caller saw the text grow piece by piece while
// writing, and then complete.
func inPieces(t *testing.T, seen []assistant.CommandAnswer, pieces []string) {
	t.Helper()
	for i, answer := range seen[:len(pieces)] {
		if want := strings.Join(pieces[:i+1], ""); answer.Markdown != want || answer.State != chat.AnswerWriting {
			t.Errorf("piece %d: %+v, want %q", i, answer, want)
		}
	}
	if last := seen[len(pieces)]; last.Markdown != strings.Join(pieces, "") || last.State != chat.AnswerDone {
		t.Errorf("the end %+v", last)
	}
}

// The caller dismisses an answer when it was read, which deletes it at
// once; nobody else can. A call that fails keeps what it wrote.
func TestACommandAnswerIsDismissedByItsCallerOnly(t *testing.T) {
	a := newCommands(t)
	a.markDefault(a.admin, a.helper.ID, true)
	bob, _ := a.bob()
	a.post(bob, a.general, "hello")
	a.writer.Err = errors.New("provider down")
	got, _, err := a.run(a.ada, a.general, module.SlashRun{Name: "catchup"})
	if err != nil {
		t.Fatal(err)
	}
	service := assistant.NewService(a.store, a.identities, a.models, a.billing, assistant.WithCommandAnswers(a.stored))
	if err := service.DismissCommandAnswer(bob, got.AnswerID); err != nil {
		t.Errorf("bob dismisses: %v", err)
	}
	answer, err := service.CommandAnswer(a.ada, got.AnswerID)
	if err != nil || answer.State != chat.AnswerFailed || answer.Markdown != "Hello there." || answer.Problem != chat.ProblemFailed {
		t.Errorf("after bob: %+v, %v", answer, err)
	}
	if err := service.DismissCommandAnswer(a.ada, got.AnswerID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.CommandAnswer(a.ada, got.AnswerID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("after ada: %v", err)
	}
}
