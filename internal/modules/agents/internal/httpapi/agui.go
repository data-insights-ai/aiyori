// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// runInput is what an AG-UI client sends (RunAgentInput): the thread, the
// run, the messages, and the answers to the interrupts of the run before.
// Its tools, context, state and forwarded properties are not used: the
// assistant has its own.
type runInput struct {
	ThreadID string       `json:"threadId"`
	RunID    string       `json:"runId"`
	Messages []runMessage `json:"messages"`
	Resume   []resumption `json:"resume"`
}

type runMessage struct {
	Role    string         `json:"role"`
	Content jsontext.Value `json:"content"`
}

// resumption answers an interrupt: its id is the confirmation's, resolved
// with {"approved": true} runs the call, anything else refuses it.
type resumption struct {
	InterruptID string         `json:"interruptId"`
	Status      string         `json:"status"`
	Payload     jsontext.Value `json:"payload"`
}

// agui runs an assistant for an AG-UI client: the newest user message is
// posted as the key's account, or the run's resume decides the
// confirmations of the run before, and the answer streams back as AG-UI
// events (README, "Answer states").
func (s *server) agui(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, s.maxBody+1))
	var in runInput
	if err != nil || int64(len(raw)) > s.maxBody || json.Unmarshal(raw, &in) != nil || in.ThreadID == "" || in.RunID == "" {
		http.Error(w, "the body is no RunAgentInput with threadId and runId", http.StatusBadRequest)
		return
	}
	assistant, err := s.ops.assistant(r.Context(), r.PathValue("agentId"))
	if err != nil {
		status := http.StatusInternalServerError
		if ref, ok := errors.AsType[*refusal](err); ok {
			status = ref.status
		}
		http.Error(w, http.StatusText(status), status)
		return
	}
	// Held before the post or the decision, so a busy endpoint does neither.
	release, err := s.follower.take(r.Context())
	if err != nil {
		http.Error(w, s.textOf(r.Context(), err), http.StatusTooManyRequests)
		return
	}
	defer release()
	st := newStream(w, in)
	st.emit(map[string]any{"type": "RUN_STARTED", "threadId": in.ThreadID, "runId": in.RunID})
	reply, from, err := s.startRun(r.Context(), assistant, in)
	if err != nil {
		st.emit(map[string]any{"type": "RUN_ERROR", "message": s.textOf(r.Context(), err)})
		return
	}
	s.streamRun(r.Context(), st, reply, from)
}

// startRun is the answer the run streams and the text of it the client
// already has: a new answer to the newest user message, or the answer
// whose confirmations the resume decides, from its text so far.
func (s *server) startRun(ctx context.Context, assistant api.DirectoryEntry, in runInput) (api.Message, string, error) {
	if len(in.Resume) == 0 {
		text := newestUserText(in.Messages)
		if text == "" {
			return api.Message{}, "", errors.New("the run has no user message with text")
		}
		reply, err := s.asker.ask(ctx, assistant, conversationOf(in.ThreadID), text, 0)
		return reply, "", err
	}
	// The text before the decision is what the run before streamed.
	list, err := s.ops.confirmations(ctx)
	if err != nil {
		return api.Message{}, "", err
	}
	var reply api.Message
	waiting := map[string]api.AgentConfirmation{}
	for _, c := range list {
		waiting[c.Id.String()] = c
		if c.Id.String() == in.Resume[0].InterruptID {
			if reply, err = s.reply(ctx, assistant.Id.String(), c.ReplyId.String()); err != nil {
				return api.Message{}, "", err
			}
		}
	}
	if reply.Answer == nil {
		return api.Message{}, "", errors.New("the interrupt waits no more: decided, expired or replaced")
	}
	for _, res := range in.Resume {
		c, ok := waiting[res.InterruptID]
		if !ok {
			return api.Message{}, "", errors.New("the interrupt waits no more: decided, expired or replaced")
		}
		if err := s.ops.decide(ctx, c, res.Status == "resolved" && approved(res.Payload)); err != nil {
			return api.Message{}, "", err
		}
	}
	return reply, reply.Markdown, nil
}

// streamRun follows the answer and streams what it writes after from. A
// text that no longer begins with what was streamed (a link taken out at
// the end, an interrupted answer begun anew) cannot be told as more of
// it: once the answer settled, a second message holds it whole.
func (s *server) streamRun(ctx context.Context, st *stream, reply api.Message, from string) {
	text := message{st: st, id: reply.Id.String()}
	if from != "" {
		text.id += ":" + st.runID // the text before was the run before's message
	}
	sent := from
	last, err := s.follower.follow(ctx, reply, func(m api.Message) error {
		if more, ok := strings.CutPrefix(m.Markdown, sent); ok && more != "" {
			text.write(more)
			sent = m.Markdown
		}
		return st.err
	})
	text.end()
	if err != nil {
		st.emit(map[string]any{"type": "RUN_ERROR", "message": s.textOf(ctx, err)})
		return
	}
	if settled(last) && last.Markdown != "" && last.Markdown != strings.TrimSpace(sent) && last.Markdown != sent {
		whole := message{st: st, id: text.id + ":final"}
		whole.write(last.Markdown)
		whole.end()
	}
	s.finish(ctx, st, last)
}

// message is a text message of the run, which starts with its first text.
type message struct {
	st      *stream
	id      string
	started bool
}

func (m *message) write(text string) {
	if !m.started {
		m.st.emit(map[string]any{"type": "TEXT_MESSAGE_START", "messageId": m.id, "role": "assistant"})
		m.started = true
	}
	m.st.emit(map[string]any{"type": "TEXT_MESSAGE_CONTENT", "messageId": m.id, "delta": text})
}

func (m *message) end() {
	if m.started {
		m.st.emit(map[string]any{"type": "TEXT_MESSAGE_END", "messageId": m.id})
	}
}

// finish ends the run by how the answer settled.
func (s *server) finish(ctx context.Context, st *stream, last api.Message) {
	switch {
	case !settled(last):
		st.stillWriting()
	case last.Answer != nil && last.Answer.State == api.AnswerStateFailed:
		st.emit(map[string]any{"type": "RUN_ERROR", "code": problemOf(last), "message": "the answer failed: " + problemOf(last)})
	case last.Answer != nil && last.Answer.State == api.AnswerStateWaiting:
		c, err := pending(ctx, s.ops, last)
		if err != nil {
			st.emit(map[string]any{"type": "RUN_ERROR", "message": s.textOf(ctx, err)})
			return
		}
		if c == nil {
			st.stillWriting()
			return
		}
		st.interrupt(last, *c)
	default:
		st.finished()
	}
}

func (s *server) textOf(ctx context.Context, err error) string {
	if e := s.rpcErrorOf(ctx, err); e != nil {
		return e.Message
	}
	return ""
}

// newestUserText is the text of the newest user message: a string, or the
// text parts of a list of parts.
func newestUserText(msgs []runMessage) string {
	for _, m := range slices.Backward(msgs) {
		if m.Role != "user" {
			continue
		}
		var text string
		if json.Unmarshal(m.Content, &text) == nil {
			return strings.TrimSpace(text)
		}
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(m.Content, &parts) != nil {
			return ""
		}
		var texts []string
		for _, p := range parts {
			if p.Type == "text" && strings.TrimSpace(p.Text) != "" {
				texts = append(texts, strings.TrimSpace(p.Text))
			}
		}
		return strings.Join(texts, "\n\n")
	}
	return ""
}

// approved reads a resolved interrupt's payload: {"approved": true} (the
// schema the interrupt names) or {"confirm": true}.
func approved(payload jsontext.Value) bool {
	var p struct {
		Approved *bool `json:"approved"`
		Confirm  *bool `json:"confirm"`
	}
	if json.Unmarshal(payload, &p) != nil {
		return false
	}
	return p.Approved != nil && *p.Approved || p.Confirm != nil && *p.Confirm
}

// stream writes AG-UI events as server-sent events, each flushed.
type stream struct {
	w               http.ResponseWriter
	rc              *http.ResponseController
	threadID, runID string
	err             error
}

func newStream(w http.ResponseWriter, in runInput) *stream {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	return &stream{w: w, rc: http.NewResponseController(w), threadID: in.ThreadID, runID: in.RunID}
}

func (st *stream) emit(event map[string]any) {
	if st.err != nil {
		return
	}
	raw, err := json.Marshal(event)
	if err == nil {
		_, err = st.w.Write(append(append([]byte("data: "), raw...), '\n', '\n'))
	}
	if err == nil {
		err = st.rc.Flush()
	}
	if err != nil {
		st.err = err
	}
}

// stillWriting ends a run whose answer goes on past the stream's time.
func (st *stream) stillWriting() {
	st.emit(map[string]any{"type": "RUN_ERROR", "code": "timedOut", "message": "the answer is still being written; Aiyori shows it in the conversation"})
}

func (st *stream) finished() {
	st.emit(map[string]any{"type": "RUN_FINISHED", "threadId": st.threadID, "runId": st.runID, "outcome": map[string]any{"type": "success"}})
}

// interrupt shows the confirmation as the tool call it is and ends the
// run with an interrupt the client resumes with its id.
func (st *stream) interrupt(reply api.Message, c api.AgentConfirmation) {
	id := c.Id.String()
	args, err := json.Marshal(c.Input)
	if err != nil {
		args = []byte("{}")
	}
	st.emit(map[string]any{"type": "TOOL_CALL_START", "toolCallId": id, "toolCallName": c.Tool, "parentMessageId": reply.Id.String()})
	st.emit(map[string]any{"type": "TOOL_CALL_ARGS", "toolCallId": id, "delta": string(args)})
	st.emit(map[string]any{"type": "TOOL_CALL_END", "toolCallId": id})
	st.emit(map[string]any{
		"type": "RUN_FINISHED", "threadId": st.threadID, "runId": st.runID,
		"outcome": map[string]any{"type": "interrupt", "interrupts": []map[string]any{{
			"id": id, "reason": "tool_call", "toolCallId": id, "expiresAt": c.ExpiresAt.UTC().Format(time.RFC3339),
			"message": "The assistant asks you to confirm " + c.Tool + " on " + c.Target + ".",
			"responseSchema": map[string]any{
				"type": "object", "required": []string{"approved"},
				"properties": map[string]any{"approved": map[string]any{"type": "boolean"}},
			},
		}}},
	})
}
