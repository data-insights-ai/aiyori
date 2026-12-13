// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"time"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A2AVersion is the A2A version the server speaks; a request must name
// it (A2A-Version), as one naming none speaks 0.3.
const A2AVersion = "1.0"

// The JSON-RPC and A2A error codes (A2A 1.0, section 5.4).
const (
	codeParse              = -32700
	codeInvalidRequest     = -32600
	codeMethodNotFound     = -32601
	codeInvalidParams      = -32602
	codeInternal           = -32603
	codeTaskNotFound       = -32001
	codeTaskNotCancelable  = -32002
	codeUnsupported        = -32004
	codeVersionUnsupported = -32009
)

type rpcRequest struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      jsontext.Value `json:"id,omitempty"`
	Method  string         `json:"method"`
	Params  jsontext.Value `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      jsontext.Value `json:"id"`
	Result  any            `json:"result,omitempty"`
	Error   *rpcError      `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return e.Message }

type sendParams struct {
	Message       a2aMessage `json:"message"`
	Configuration struct {
		ReturnImmediately bool `json:"returnImmediately,omitzero"`
	} `json:"configuration,omitzero"`
}

type a2aMessage struct {
	MessageID string         `json:"messageId"`
	ContextID string         `json:"contextId,omitempty"`
	TaskID    string         `json:"taskId,omitempty"`
	Role      string         `json:"role"`
	Parts     []a2aPart      `json:"parts"`
	Metadata  map[string]any `json:"metadata,omitempty"`
}

type a2aPart struct {
	Text      string         `json:"text,omitempty"`
	Data      jsontext.Value `json:"data,omitempty"`
	MediaType string         `json:"mediaType,omitempty"`
}

type a2aTask struct {
	ID        string        `json:"id"`
	ContextID string        `json:"contextId"`
	Status    a2aStatus     `json:"status"`
	Artifacts []a2aArtifact `json:"artifacts,omitempty"`
}

type a2aStatus struct {
	State     string      `json:"state"`
	Message   *a2aMessage `json:"message,omitempty"`
	Timestamp time.Time   `json:"timestamp"`
}

type a2aArtifact struct {
	ArtifactID string    `json:"artifactId"`
	Name       string    `json:"name"`
	Parts      []a2aPart `json:"parts"`
}

// taskOf is an answer as an A2A task (README, "Answer states").
func taskOf(reply api.Message, waiting *api.AssistantConfirmation, now time.Time) a2aTask {
	t := a2aTask{ID: reply.Id.String(), ContextID: conversationOfReply(reply).id(), Status: a2aStatus{State: "TASK_STATE_WORKING", Timestamp: now}}
	if reply.Answer == nil {
		return t
	}
	switch reply.Answer.State {
	case api.AnswerStateQueued:
		t.Status.State = "TASK_STATE_SUBMITTED"
	case api.AnswerStateDone:
		t.Status.State = "TASK_STATE_COMPLETED"
		t.Artifacts = []a2aArtifact{{ArtifactID: reply.Id.String(), Name: "answer", Parts: []a2aPart{{Text: reply.Markdown, MediaType: "text/markdown"}}}}
	case api.AnswerStateFailed:
		t.Status.State = "TASK_STATE_FAILED"
		t.Status.Message = agentText(reply, "The answer failed: "+problemOf(reply)+".")
	case api.AnswerStateWaiting:
		if waiting != nil {
			t.Status.State = "TASK_STATE_INPUT_REQUIRED"
			t.Status.Message = confirmationMessage(reply, *waiting)
		}
	}
	return t
}

func problemOf(m api.Message) string {
	if m.Answer == nil || m.Answer.Problem == nil {
		return string(api.AnswerProblemFailed)
	}
	return string(*m.Answer.Problem)
}

func agentText(reply api.Message, text string) *a2aMessage {
	return &a2aMessage{MessageID: reply.Id.String() + "-status", TaskID: reply.Id.String(), ContextID: conversationOfReply(reply).id(),
		Role: "ROLE_AGENT", Parts: []a2aPart{{Text: text}}}
}

// confirmationMessage asks the caller to decide the call: a data part
// names it, and the answer is a message with this task's id and a data
// part {"confirm": true} or {"confirm": false}.
func confirmationMessage(reply api.Message, c api.AssistantConfirmation) *a2aMessage {
	m := agentText(reply, "The assistant asks you to confirm a tool call before it goes on: "+c.Tool+" on "+c.Target+
		". Answer with a message naming this task and a data part {\"confirm\": true} to run it or {\"confirm\": false} to refuse it, before "+
		c.ExpiresAt.UTC().Format(time.RFC3339)+". Approving needs a key with the scope "+identity.ScopeAssistantConfirmationWrite+
		"; without it, refuse or ask the person to decide in Aiyori.")
	data, err := json.Marshal(map[string]string{
		"confirmationId": c.Id.String(), "tool": c.Tool, "target": c.Target, "expiresAt": c.ExpiresAt.UTC().Format(time.RFC3339),
	})
	if err == nil {
		m.Parts = append(m.Parts, a2aPart{Data: data})
	}
	return m
}
