// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// a2a answers one JSON-RPC request of A2A 1.0: SendMessage, GetTask and
// CancelTask; streaming, push notifications and listing are not offered
// (the card says so). A request that names no A2A-Version speaks 0.3,
// which is refused.
func (s *server) a2a(w http.ResponseWriter, r *http.Request) {
	major, _, _ := strings.Cut(cmpOr(r.Header.Get("A2A-Version"), r.URL.Query().Get("A2A-Version")), ".")
	if major != "1" {
		writeRPC(w, nil, nil, &rpcError{Code: codeVersionUnsupported, Message: "this agent speaks A2A " + A2AVersion + "; send A2A-Version: " + A2AVersion})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, s.maxBody+1))
	if err != nil || int64(len(raw)) > s.maxBody {
		writeRPC(w, nil, nil, &rpcError{Code: codeInvalidRequest, Message: "the request is unreadable or too large"})
		return
	}
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		writeRPC(w, nil, nil, &rpcError{Code: codeParse, Message: "the request is no JSON-RPC request"})
		return
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		writeRPC(w, req.ID, nil, &rpcError{Code: codeInvalidRequest, Message: "a JSON-RPC 2.0 request with a method"})
		return
	}
	result, err := s.dispatch(r.Context(), r.PathValue("assistantId"), req)
	writeRPC(w, req.ID, result, s.rpcErrorOf(r.Context(), err))
}

func (s *server) dispatch(ctx context.Context, assistantID string, req rpcRequest) (any, error) {
	switch req.Method {
	case "SendMessage":
		var p sendParams
		if err := json.Unmarshal(cmpOr(req.Params, jsontext.Value("{}")), &p); err != nil {
			return nil, &rpcError{Code: codeInvalidParams, Message: "params: a SendMessageRequest"}
		}
		t, err := s.send(ctx, assistantID, p)
		return map[string]any{"task": t}, err
	case "GetTask", "CancelTask":
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(cmpOr(req.Params, jsontext.Value("{}")), &p); err != nil || p.ID == "" {
			return nil, &rpcError{Code: codeInvalidParams, Message: "params: the task's id"}
		}
		t, err := s.task(ctx, assistantID, p.ID)
		if err == nil && req.Method == "CancelTask" {
			return nil, &rpcError{Code: codeTaskNotCancelable, Message: "an answer cannot be canceled; refuse its confirmation instead"}
		}
		return t, err
	case "SendStreamingMessage", "SubscribeToTask", "ListTasks", "GetExtendedAgentCard",
		"CreateTaskPushNotificationConfig", "GetTaskPushNotificationConfig", "ListTaskPushNotificationConfigs", "DeleteTaskPushNotificationConfig":
		return nil, &rpcError{Code: codeUnsupported, Message: req.Method + " is not offered: send messages and read tasks with GetTask"}
	}
	return nil, &rpcError{Code: codeMethodNotFound, Message: "no method " + req.Method}
}

// send posts the agent's text, or decides the confirmation of the task it
// names, and answers with the task once it settles or Wait ends.
func (s *server) send(ctx context.Context, assistantID string, p sendParams) (a2aTask, error) {
	assistant, err := s.ops.assistant(ctx, assistantID)
	if err != nil {
		return a2aTask{}, err
	}
	hops := hopsOf(p.Message.Metadata)
	if hops < 0 || hops > s.maxDepth {
		return a2aTask{}, &rpcError{Code: codeInvalidRequest, Message: "the message comes through too many agents; the chain stops here"}
	}
	wait := !p.Configuration.ReturnImmediately
	if wait {
		// Held before the post, so a busy endpoint posts nothing.
		release, err := s.follower.take(ctx)
		if err != nil {
			return a2aTask{}, err
		}
		defer release()
	}
	var reply api.Message
	if p.Message.TaskID != "" {
		reply, err = s.decide(ctx, assistant, p.Message)
	} else {
		text := textOf(p.Message.Parts)
		if text == "" {
			return a2aTask{}, &rpcError{Code: codeInvalidParams, Message: "message: at least one text part"}
		}
		reply, err = s.asker.ask(ctx, assistant, conversationOf(p.Message.ContextID), text, max(hops, 1))
	}
	if err != nil {
		return a2aTask{}, err
	}
	if wait {
		waitCtx, cancel := context.WithTimeout(ctx, s.wait)
		reply, err = s.follower.follow(waitCtx, reply, func(api.Message) error { return nil })
		cancel()
		if err != nil {
			return a2aTask{}, err
		}
	}
	return s.taskOfReply(ctx, reply)
}

// decide answers the confirmation the named task waits for with the data
// part {"confirm": true|false}.
func (s *server) decide(ctx context.Context, assistant api.DirectoryEntry, m a2aMessage) (api.Message, error) {
	reply, err := s.reply(ctx, assistant.Id.String(), m.TaskID)
	if err != nil {
		return api.Message{}, err
	}
	confirm, ok := confirmOf(m.Parts)
	if !ok {
		return api.Message{}, &rpcError{Code: codeInvalidParams, Message: "a message naming a task answers its confirmation" +
			" with a data part {\"confirm\": true|false}; start a new task without taskId"}
	}
	c, err := pending(ctx, s.ops, reply)
	if err != nil {
		return api.Message{}, err
	}
	if c == nil {
		return api.Message{}, &rpcError{Code: codeInvalidRequest, Message: "the task waits for no confirmation"}
	}
	if _, err := s.ops.decide(ctx, c.Id.String(), confirm); err != nil {
		return api.Message{}, err
	}
	return s.ops.message(ctx, reply.Id.String())
}

// task is GetTask: the answer as it is now.
func (s *server) task(ctx context.Context, assistantID, id string) (a2aTask, error) {
	reply, err := s.reply(ctx, assistantID, id)
	if err != nil {
		return a2aTask{}, err
	}
	return s.taskOfReply(ctx, reply)
}

// reply is the answer a task names: a message of this assistant with an
// answer that the caller reads; anything else is no task of it.
func (s *server) reply(ctx context.Context, assistantID, id string) (api.Message, error) {
	m, err := s.ops.message(ctx, id)
	if r, ok := errors.AsType[*refusal](err); ok && r.status == http.StatusNotFound {
		return api.Message{}, &rpcError{Code: codeTaskNotFound, Message: "no such task, or out of this key's reach"}
	}
	if err != nil {
		return api.Message{}, err
	}
	if m.Answer == nil || m.AuthorId.String() != assistantID {
		return api.Message{}, &rpcError{Code: codeTaskNotFound, Message: "no such task of this assistant"}
	}
	return m, nil
}

func (s *server) taskOfReply(ctx context.Context, reply api.Message) (a2aTask, error) {
	var waiting *api.AssistantConfirmation
	if reply.Answer != nil && reply.Answer.State == api.AnswerStateWaiting {
		var err error
		if waiting, err = pending(ctx, s.ops, reply); err != nil {
			return a2aTask{}, err
		}
	}
	return taskOf(reply, waiting, s.now()), nil
}

// rpcErrorOf is err as the agent reads it: a refusal of the API with its
// words, an endpoint's own refusal as it is, anything else logged.
func (s *server) rpcErrorOf(ctx context.Context, err error) *rpcError {
	if err == nil {
		return nil
	}
	if e, ok := errors.AsType[*rpcError](err); ok {
		return e
	}
	if r, ok := errors.AsType[*refusal](err); ok {
		return &rpcError{Code: codeInvalidRequest, Message: r.Error()}
	}
	if errors.Is(err, errNotAsked) || errors.Is(err, errBusy) {
		return &rpcError{Code: codeInvalidRequest, Message: err.Error()}
	}
	s.logger.LogAttrs(ctx, slog.LevelError, "agents: A2A request failed", slog.Any("error", err))
	return &rpcError{Code: codeInternal, Message: "the request failed inside Aiyori; try again"}
}

// hopsOf is the hops a message declares; none is zero, anything but a
// whole number is refused as too many.
func hopsOf(meta map[string]any) int {
	v, ok := meta[chat.AgentHopsKey]
	if !ok {
		return 0
	}
	f, ok := v.(float64)
	if !ok || f != math.Trunc(f) || f > math.MaxInt32 {
		return math.MaxInt32
	}
	return int(f)
}

// textOf is a message's text parts, joined.
func textOf(parts []a2aPart) string {
	var texts []string
	for _, p := range parts {
		if t := strings.TrimSpace(p.Text); t != "" {
			texts = append(texts, t)
		}
	}
	return strings.Join(texts, "\n\n")
}

// confirmOf is the decision of a data part {"confirm": bool}.
func confirmOf(parts []a2aPart) (confirm, ok bool) {
	for _, p := range parts {
		var d struct {
			Confirm *bool `json:"confirm"`
		}
		if len(p.Data) > 0 && json.Unmarshal(p.Data, &d) == nil && d.Confirm != nil {
			return *d.Confirm, true
		}
	}
	return false, false
}

func writeRPC(w http.ResponseWriter, id jsontext.Value, result any, e *rpcError) {
	res := rpcResponse{JSONRPC: "2.0", ID: cmpOr(id, jsontext.Value("null"))}
	if e != nil {
		res.Error = e
	} else {
		res.Result = result
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.MarshalWrite(w, res) // the client went away
}

// cmpOr is the first of a and b that is not empty.
func cmpOr[T ~string | ~[]byte](a, b T) T {
	if len(a) > 0 {
		return a
	}
	return b
}
