// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bufio"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
)

// hi is a RunAgentInput on thread whose only message is the user's "Hi".
func hi(thread string) map[string]any {
	return map[string]any{"threadId": thread, "runId": "r", "messages": []map[string]any{{"role": "user", "content": "Hi"}}}
}

// run posts a RunAgentInput and reads the events it streams.
func run(t *testing.T, h http.Handler, assistant uuid.UUID, input map[string]any) []map[string]any {
	t.Helper()
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/ag-ui/agents/"+assistant.String(), strings.NewReader(string(body)))
	rec := httptest.NewRecorder()
	apitest.Validated(t, h, api.BasePath).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("%d %s: %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
	var events []map[string]any
	sc := bufio.NewScanner(rec.Body)
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok {
			continue
		}
		var e map[string]any
		if err := json.Unmarshal([]byte(data), &e); err != nil {
			t.Fatal(err)
		}
		events = append(events, e)
	}
	return events
}

func kinds(events []map[string]any) []string {
	out := make([]string, len(events))
	for i, e := range events {
		out[i], _ = e["type"].(string)
	}
	return out
}

// A run posts the newest user message, streams the answer's text as it
// grows, shows a confirmation as a tool call and ends in an interrupt;
// the next run resumes it with the confirmation's id and streams the rest.
func TestAnAGUIRunStreamsTheAnswerAndResumesAfterTheInterrupt(t *testing.T) {
	f := newFake(t, []step{{state: api.AnswerStateWriting, text: "I will"}, {state: api.AnswerStateWriting, text: "I will send it."},
		{state: api.AnswerStateWaiting, text: "I will send it.", waiting: true}},
		[]step{{state: api.AnswerStateDone, text: "I will send it. Sent."}})
	h := endpoints(t, f)
	thread := "channel:" + f.reach[0].String()
	events := run(t, h, f.assistant, map[string]any{
		"threadId": thread, "runId": "r1", "state": map[string]any{}, "tools": []any{}, "context": []any{},
		"messages": []map[string]any{{"id": "1", "role": "user", "content": "old"}, {"id": "2", "role": "assistant", "content": "x"},
			{"id": "3", "role": "user", "content": []map[string]any{{"type": "text", "text": "Mail Ada"}}}},
	})
	want := []string{"RUN_STARTED", "TEXT_MESSAGE_START", "TEXT_MESSAGE_CONTENT", "TEXT_MESSAGE_CONTENT", "TEXT_MESSAGE_END",
		"TOOL_CALL_START", "TOOL_CALL_ARGS", "TOOL_CALL_END", "RUN_FINISHED"}
	if got := kinds(events); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("events %v", got)
	}
	if f.posted[0].Markdown != "<@"+f.assistant.String()+"> Mail Ada" {
		t.Errorf("posted %q", f.posted[0].Markdown)
	}
	if events[2]["delta"] != "I will" || events[3]["delta"] != " send it." {
		t.Errorf("deltas %v %v", events[2], events[3])
	}
	outcome, _ := events[8]["outcome"].(map[string]any)
	interrupts, _ := outcome["interrupts"].([]any)
	if outcome["type"] != "interrupt" || len(interrupts) != 1 {
		t.Fatalf("outcome %v", outcome)
	}
	interrupt, _ := interrupts[0].(map[string]any)
	id, _ := interrupt["id"].(string)
	if interrupt["reason"] != "tool_call" || interrupt["toolCallId"] != id || events[5]["toolCallName"] != "mail__send" {
		t.Errorf("interrupt %v", interrupt)
	}
	resumed := run(t, h, f.assistant, map[string]any{
		"threadId": thread, "runId": "r2", "messages": []any{},
		"resume": []map[string]any{{"interruptId": id, "status": "resolved", "payload": map[string]any{"approved": true}}},
	})
	if got := kinds(resumed); strings.Join(got, " ") != "RUN_STARTED TEXT_MESSAGE_START TEXT_MESSAGE_CONTENT TEXT_MESSAGE_END RUN_FINISHED" {
		t.Fatalf("resumed %v", got)
	}
	if resumed[2]["delta"] != " Sent." || len(f.decided) != 1 || !f.decided[0] || len(f.posted) != 1 {
		t.Errorf("resumed %v, decided %v", resumed[2], f.decided)
	}
}

// A failed answer ends the run with RUN_ERROR and its problem; a channel
// the key does not reach too, before anything is posted.
func TestAFailedRunIsAnError(t *testing.T) {
	f := newFake(t, []step{{state: api.AnswerStateFailed}}, nil)
	h := endpoints(t, f)
	events := run(t, h, f.assistant, hi("any"))
	if got := kinds(events); strings.Join(got, " ") != "RUN_STARTED RUN_ERROR" || events[1]["code"] != "failed" {
		t.Errorf("events %v", events)
	}
	outside := run(t, h, f.assistant, hi("channel:"+uuid.NewV7().String()))
	if got := kinds(outside); strings.Join(got, " ") != "RUN_STARTED RUN_ERROR" || len(f.posted) != 1 {
		t.Errorf("outside %v, posted %d", outside, len(f.posted))
	}
}

// textsOf puts the messages of a run together as a client does.
func textsOf(t *testing.T, events []map[string]any) []string {
	t.Helper()
	var texts []string
	open := ""
	for _, e := range events {
		id, _ := e["messageId"].(string)
		switch e["type"] {
		case "TEXT_MESSAGE_START":
			if open != "" {
				t.Errorf("%s starts within %s", id, open)
			}
			open = id
			texts = append(texts, "")
		case "TEXT_MESSAGE_CONTENT":
			delta, _ := e["delta"].(string)
			if id != open || delta == "" {
				t.Errorf("content %v outside its message %s", e, open)
			}
			texts[len(texts)-1] += delta
		case "TEXT_MESSAGE_END":
			if id != open {
				t.Errorf("%s ends within %s", id, open)
			}
			open = ""
		}
	}
	if open != "" {
		t.Errorf("%s never ended", open)
	}
	return texts
}

// An answer whose text changed after it was streamed (a link the reader
// may not follow is taken out, an interrupted answer began anew) ends
// with a message of the whole text as it is; one that only lost the
// space at its end does not.
func TestAnAnswerRewrittenWhileItStreamedIsRestated(t *testing.T) {
	for name, tc := range map[string]struct {
		steps []step
		want  []string
	}{
		"rewritten at the end": {
			[]step{{state: api.AnswerStateWriting, text: "Per [1], the launch"}, {state: api.AnswerStateDone, text: "Per the plan, the launch is on Friday."}},
			[]string{"Per [1], the launch", "Per the plan, the launch is on Friday."},
		},
		"begun anew": {
			[]step{{state: api.AnswerStateWriting, text: "The launch is"}, {state: api.AnswerStateWriting, text: "We"},
				{state: api.AnswerStateWriting, text: "We launch"}, {state: api.AnswerStateDone, text: "We launch on Friday."}},
			[]string{"The launch is", "We launch on Friday."},
		},
		"shortened": {
			[]step{{state: api.AnswerStateWriting, text: "On Friday. See [1]"}, {state: api.AnswerStateDone, text: "On Friday."}},
			[]string{"On Friday. See [1]", "On Friday."},
		},
		"trimmed": {
			[]step{{state: api.AnswerStateWriting, text: "On Friday.\n\n"}, {state: api.AnswerStateDone, text: "On Friday."}},
			[]string{"On Friday.\n\n"},
		},
		"another text for a moment": {
			[]step{{state: api.AnswerStateWriting, text: "Ask <@"}, {state: api.AnswerStateWriting, text: "Ask"},
				{state: api.AnswerStateDone, text: "Ask <@ada> first."}},
			[]string{"Ask <@ada> first."},
		},
	} {
		f := newFake(t, tc.steps, nil)
		events := run(t, endpoints(t, f), f.assistant, hi("any"))
		if got := textsOf(t, events); !slices.Equal(got, tc.want) || events[len(events)-1]["type"] != "RUN_FINISHED" {
			t.Errorf("%s: texts %q, events %v", name, got, kinds(events))
		}
	}
}
