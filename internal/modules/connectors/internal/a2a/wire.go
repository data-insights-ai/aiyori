// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package a2a

import (
	"encoding/json/jsontext"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// pollEvery is how often a long job asks an agent's task for its state;
// A2A names no interval.
const pollEvery = 5 * time.Second

// The JSON-RPC envelope (A2A 1.0, section 9).
type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type rpcResponse struct {
	Result jsontext.Value `json:"result,omitempty"`
	Error  *rpcError      `json:"error,omitempty"`
}

// rpcError is a JSON-RPC error the agent answered.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("a2a error %d: %s", e.Code, e.Message) }

// The roles and task states of A2A 1.0, as ProtoJSON writes them.
const (
	roleUser = "ROLE_USER"
)

// taskState is a task's state.
type taskState string

// The states of a task.
const (
	stateSubmitted     taskState = "TASK_STATE_SUBMITTED"
	stateWorking       taskState = "TASK_STATE_WORKING"
	stateCompleted     taskState = "TASK_STATE_COMPLETED"
	stateFailed        taskState = "TASK_STATE_FAILED"
	stateCanceled      taskState = "TASK_STATE_CANCELED"
	stateInputRequired taskState = "TASK_STATE_INPUT_REQUIRED"
	stateRejected      taskState = "TASK_STATE_REJECTED"
	stateAuthRequired  taskState = "TASK_STATE_AUTH_REQUIRED"
)

// settled says Aiyori has the task's last word: it ended, or it waits for
// input or authorization Aiyori cannot give.
func (s taskState) settled() bool { return s != stateSubmitted && s != stateWorking && s != "" }

// status is the state as an MCP task's status, which long jobs follow.
func (s taskState) status() string {
	switch s {
	case stateFailed, stateRejected:
		return connectors.TaskFailed
	case stateCanceled:
		return connectors.TaskCanceled
	case stateCompleted, stateInputRequired, stateAuthRequired:
		return connectors.TaskCompleted
	}
	return connectors.TaskWorking
}

// note is what a result says of a state that is not plain completion.
func (s taskState) note() string {
	switch s {
	case stateInputRequired:
		return "The agent asks for more input; send it a new message with everything it needs."
	case stateAuthRequired:
		return "The agent asks for an authorization Aiyori cannot give."
	case stateFailed, stateRejected, stateCanceled:
		return "The agent's task ended as " + strings.ToLower(strings.TrimPrefix(string(s), "TASK_STATE_")) + "."
	}
	return ""
}

type sendParams struct {
	Message       message           `json:"message"`
	Configuration sendConfiguration `json:"configuration"`
}

type sendConfiguration struct {
	AcceptedOutputModes []string `json:"acceptedOutputModes"`
	ReturnImmediately   bool     `json:"returnImmediately,omitzero"`
}

type message struct {
	MessageID string         `json:"messageId"`
	Role      string         `json:"role"`
	Parts     []part         `json:"parts"`
	Metadata  map[string]any `json:"metadata,omitempty"`
}

// part is one of a text, raw bytes, a URL or data, with a file's name and
// media type.
type part struct {
	Text      string         `json:"text,omitempty"`
	Raw       []byte         `json:"raw,omitempty"`
	URL       string         `json:"url,omitempty"`
	Data      jsontext.Value `json:"data,omitempty"`
	Filename  string         `json:"filename,omitempty"`
	MediaType string         `json:"mediaType,omitempty"`
}

// text is the part for the model: a file only by name, type and size,
// never its address or bytes, which it could not use.
func (p part) text() string {
	switch {
	case p.Text != "":
		return p.Text
	case len(p.Data) > 0:
		return string(p.Data)
	case p.URL != "" || len(p.Raw) > 0:
		return "[a file: " + strconv.Quote(p.Filename) + ", " + p.MediaType + ", " + strconv.Itoa(len(p.Raw)) + " bytes inline]"
	}
	return ""
}

type sendResult struct {
	Task    *task    `json:"task,omitempty"`
	Message *message `json:"message,omitempty"`
}

type task struct {
	ID        string     `json:"id"`
	ContextID string     `json:"contextId,omitempty"`
	Status    taskStatus `json:"status"`
	Artifacts []artifact `json:"artifacts,omitempty"`
}

type taskStatus struct {
	State   taskState `json:"state"`
	Message *message  `json:"message,omitempty"`
}

type artifact struct {
	ArtifactID string `json:"artifactId"`
	Name       string `json:"name,omitempty"`
	Parts      []part `json:"parts"`
}

// remote is the task as a long job follows it.
func (t task) remote() *connectors.RemoteTask {
	return &connectors.RemoteTask{ID: t.ID, Status: t.Status.State.status(), Message: t.statusText(), PollEvery: pollEvery}
}

func (t task) statusText() string {
	if t.Status.Message == nil {
		return ""
	}
	return strings.Join(bounded(t.Status.Message.Parts, maxResultText), "\n")
}

// result is the task's last word: a note on its state, its status
// message and its artifacts' parts.
func (t task) result() connectors.RemoteResult {
	var parts []part
	if n := t.Status.State.note(); n != "" {
		parts = append(parts, part{Text: n})
	}
	if t.Status.Message != nil {
		parts = append(parts, t.Status.Message.Parts...)
	}
	for _, a := range t.Artifacts {
		parts = append(parts, a.Parts...)
	}
	failed := t.Status.State == stateFailed || t.Status.State == stateRejected || t.Status.State == stateCanceled
	return connectors.RemoteResult{Texts: bounded(parts, maxResultText), IsError: failed}
}

type agentCard struct {
	Name                string           `json:"name"`
	Description         string           `json:"description,omitempty"`
	SupportedInterfaces []agentInterface `json:"supportedInterfaces"`
	Skills              []agentSkill     `json:"skills,omitempty"`
}

type agentInterface struct {
	URL             string `json:"url"`
	ProtocolBinding string `json:"protocolBinding"`
	ProtocolVersion string `json:"protocolVersion"`
}

type agentSkill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// jsonRPC is the card's first JSON-RPC interface of A2A 1.x over https on
// host.
func (c agentCard) jsonRPC(host string) (string, bool) {
	for _, i := range c.SupportedInterfaces {
		major, _, _ := strings.Cut(i.ProtocolVersion, ".")
		if !strings.EqualFold(i.ProtocolBinding, "JSONRPC") || major != "1" {
			continue
		}
		if !strings.HasPrefix(i.URL, "https://") || !strings.EqualFold(hostOf(i.URL), host) {
			continue
		}
		return i.URL, true
	}
	return "", false
}
