// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
)

type rpcAnswer struct {
	Result struct {
		Task struct {
			ID        string `json:"id"`
			ContextID string `json:"contextId"`
			Status    struct {
				State   string `json:"state"`
				Message *struct {
					Parts []map[string]any `json:"parts"`
				} `json:"message"`
			} `json:"status"`
			Artifacts []struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"artifacts"`
		} `json:"task"`
		ID string `json:"id"`
	} `json:"result"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func rpc(t *testing.T, h http.Handler, assistant uuid.UUID, version, method string, params any) rpcAnswer {
	t.Helper()
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 7, "method": method, "params": params})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/a2a/assistants/"+assistant.String(), strings.NewReader(string(body)))
	if version != "" {
		req.Header.Set("A2A-Version", version)
	}
	rec := httptest.NewRecorder()
	apitest.Validated(t, h, api.BasePath).ServeHTTP(rec, req)
	var out rpcAnswer
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("%d: %s", rec.Code, rec.Body)
	}
	return out
}

func message(text, contextID, taskID string, meta map[string]any, parts ...map[string]any) map[string]any {
	if text != "" {
		parts = append(parts, map[string]any{"text": text})
	}
	m := map[string]any{"messageId": "m", "role": "ROLE_USER", "parts": parts, "contextId": contextID, "taskId": taskID}
	if meta != nil {
		m["metadata"] = meta
	}
	return map[string]any{"message": m}
}

var plainAnswer = []step{{state: api.AnswerStateWriting, text: "Mon"}, {state: api.AnswerStateDone, text: "Monday was quiet."}}

// SendMessage posts the agent's text as a mention in the channel it names,
// declaring the hops that led to it, waits for the answer and returns it as the
// task's artifact; its context is the answer's thread.
func TestSendMessageAsksTheAssistantAndAnswersWithItsAnswer(t *testing.T) {
	f := newFake(t, plainAnswer, nil)
	h := endpoints(t, f)
	out := rpc(t, h, f.assistant, "1.0", "SendMessage", message("How was Monday?", "channel:"+f.reach[0].String(), "", map[string]any{"aiyori.hops": 2}))
	task := out.Result.Task
	if out.Error != nil || task.Status.State != "TASK_STATE_COMPLETED" || len(task.Artifacts) != 1 || task.Artifacts[0].Parts[0].Text != "Monday was quiet." {
		t.Fatalf("%+v", out)
	}
	if len(f.posted) != 1 || f.posted[0].Markdown != "<@"+f.assistant.String()+"> How was Monday?" || f.postedIn[0] != f.reach[0] {
		t.Errorf("posted %+v", f.posted)
	}
	if hops := f.posted[0].AgentHops; hops == nil || *hops != 2 {
		t.Errorf("hops %v, want 2", hops)
	}
	if want := "thread:" + f.reach[0].String() + ":" + f.reply.ThreadRootId.String(); task.ContextID != want || task.ID != f.reply.Id.String() {
		t.Errorf("context %s, want %s", task.ContextID, want)
	}
}

// Without a context the message goes to the direct conversation, without
// a mention, and a message that declares no hops counts as one.
func TestAMessageWithoutContextGoesToTheDirectConversation(t *testing.T) {
	f := newFake(t, plainAnswer, nil)
	out := rpc(t, endpoints(t, f), f.assistant, "1.0", "SendMessage", message("Hi", "", "", nil))
	if hops := f.posted[0].AgentHops; out.Error != nil || f.postedIn[0] != f.dm || f.posted[0].Markdown != "Hi" || hops == nil || *hops != 1 {
		t.Fatalf("%+v %+v", out, f.posted)
	}
	if out.Result.Task.ContextID != "channel:"+f.dm.String() {
		t.Errorf("context %s", out.Result.Task.ContextID)
	}
}

// What the key cannot reach is refused, and nothing is posted; so is a
// chain of agents too long, an old version, and what the server does not
// offer.
func TestRefusals(t *testing.T) {
	f := newFake(t, plainAnswer, nil)
	h := endpoints(t, f)
	cases := map[string]struct {
		version, method string
		params          any
		code            int
	}{
		"outside the key's channels": {"1.0", "SendMessage", message("Hi", "channel:"+uuid.NewV7().String(), "", nil), -32600},
		"too many hops":              {"1.0", "SendMessage", message("Hi", "", "", map[string]any{"aiyori.hops": 4}), -32600},
		"hops that are no number":    {"1.0", "SendMessage", message("Hi", "", "", map[string]any{"aiyori.hops": "1"}), -32600},
		"no text":                    {"1.0", "SendMessage", message("", "", "", nil), -32602},
		"A2A 0.3":                    {"", "SendMessage", message("Hi", "", "", nil), -32009},
		"streaming":                  {"1.0", "SendStreamingMessage", message("Hi", "", "", nil), -32004},
		"an unknown method":          {"1.0", "message/send", message("Hi", "", "", nil), -32601},
		"an unknown task":            {"1.0", "GetTask", map[string]any{"id": uuid.NewV7().String()}, -32001},
	}
	for name, c := range cases {
		out := rpc(t, h, f.assistant, c.version, c.method, c.params)
		if out.Error == nil || out.Error.Code != c.code {
			t.Errorf("%s: %+v", name, out)
		}
	}
	if len(f.posted) != 0 {
		t.Errorf("posted %+v", f.posted)
	}
	if out := rpc(t, h, uuid.NewV7(), "1.0", "SendMessage", message("Hi", "", "", nil)); out.Error == nil {
		t.Error("an unknown assistant answered")
	}
}

// A call that waits for the caller is input-required with what it would
// do; a message naming the task with {"confirm": true} decides it, and the
// answer goes on to the end.
func TestAConfirmationIsInputRequiredAndAnsweredWithData(t *testing.T) {
	f := newFake(t, []step{{state: api.AnswerStateWriting, text: "I will send it."}, {state: api.AnswerStateWaiting, text: "I will send it.", waiting: true}},
		[]step{{state: api.AnswerStateDone, text: "I will send it. Sent."}})
	h := endpoints(t, f)
	out := rpc(t, h, f.assistant, "1.0", "SendMessage", message("Mail Ada", "", "", nil))
	task := out.Result.Task
	if task.Status.State != "TASK_STATE_INPUT_REQUIRED" || task.Status.Message == nil || len(task.Status.Message.Parts) != 2 {
		t.Fatalf("%+v", out)
	}
	data, _ := task.Status.Message.Parts[1]["data"].(map[string]any)
	if data["tool"] != "mail__send" || data["confirmationId"] != f.confirmation.Id.String() {
		t.Errorf("data %v", data)
	}
	if again := rpc(t, h, f.assistant, "1.0", "SendMessage", message("yes", "", task.ID, nil)); again.Error == nil {
		t.Error("a text answered the confirmation")
	}
	done := rpc(t, h, f.assistant, "1.0", "SendMessage", message("", "", task.ID, nil, map[string]any{"data": map[string]any{"confirm": true}}))
	if done.Error != nil || done.Result.Task.Status.State != "TASK_STATE_COMPLETED" || len(f.decided) != 1 || !f.decided[0] {
		t.Fatalf("%+v decided %v", done, f.decided)
	}
	got := rpc(t, h, f.assistant, "1.0", "GetTask", map[string]any{"id": task.ID})
	if got.Result.ID != task.ID {
		t.Errorf("GetTask %+v", got)
	}
	if c := rpc(t, h, f.assistant, "1.0", "CancelTask", map[string]any{"id": task.ID}); c.Error == nil || c.Error.Code != -32002 {
		t.Errorf("CancelTask %+v", c)
	}
}

// The card names the endpoint, its binding and version, and the key.
func TestTheCardNamesTheEndpoint(t *testing.T) {
	f := newFake(t, nil, nil)
	h := endpoints(t, f)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/a2a/assistants/"+f.assistant.String()+"/agent-card.json", nil)
	rec := httptest.NewRecorder()
	apitest.Validated(t, h, api.BasePath).ServeHTTP(rec, req)
	var card struct {
		Name       string `json:"name"`
		Interfaces []struct {
			URL, ProtocolBinding, ProtocolVersion string
		} `json:"supportedInterfaces"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &card, json.MatchCaseInsensitiveNames(true)); err != nil || card.Name != "Helper" || len(card.Interfaces) != 1 {
		t.Fatalf("%s: %v", rec.Body, err)
	}
	i := card.Interfaces[0]
	if i.URL != "https://chat.example/api/v1/a2a/assistants/"+f.assistant.String() || i.ProtocolBinding != "JSONRPC" ||
		i.ProtocolVersion != "1.0" {
		t.Errorf("%+v", i)
	}
	req = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/a2a/assistants/"+uuid.NewV7().String()+"/agent-card.json", nil)
	rec = httptest.NewRecorder()
	apitest.Validated(t, h, api.BasePath).ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("an unknown assistant's card: %d", rec.Code)
	}
}
