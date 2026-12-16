// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"testing"
)

// list_workflows resolves the channel and lists its workflows through
// listWorkflows; start_workflow starts one through startWorkflowRun with
// the command's text. Both answer what the api answers the caller.
func TestTheWorkflowToolsGoThroughTheirOperations(t *testing.T) {
	const channel, workflow, run = "0199a5a4-0000-7000-8000-000000000001", "0199a5a4-0000-7000-8000-000000000030", "0199a5a4-0000-7000-8000-000000000040"
	var sent map[string]any
	api := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/channels/"+channel:
			_, _ = io.WriteString(w, `{"id":"`+channel+`","kind":"public","name":"general","topic":"","encrypted":false,`+
				`"createdBy":"0199a5a4-0000-7000-8000-000000000002","createdAt":"2026-11-01T10:00:00Z","archived":false}`)
		case r.URL.Path == "/api/v1/workflows" && r.URL.Query().Get("channelId") == channel:
			_, _ = io.WriteString(w, `{"items":[{"id":"`+workflow+`","channelId":"`+channel+`","scope":"channel","name":"Stand-up","enabled":true,`+
				`"manageable":false,"version":2,"definition":{"trigger":{"kind":"command","command":"standup"},"steps":[]},`+
				`"createdAt":"2026-11-01T10:00:00Z","updatedAt":"2026-11-01T10:00:00Z"}]}`)
		case r.URL.Path == "/api/v1/workflows/"+workflow+"/runs" && r.Method == http.MethodPost:
			if err := json.UnmarshalRead(r.Body, &sent); err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"`+run+`","workflowId":"`+workflow+`","channelId":"`+channel+`","version":2,"state":"running",`+
				`"trigger":"command","steps":[],"createdAt":"2026-11-28T10:00:00Z","updatedAt":"2026-11-28T10:00:00Z"}`)
		default:
			http.NotFound(w, r)
		}
	}
	listed := answer(rpc(t, catalog(t), api, nil, "tools/call", map[string]any{"name": "list_workflows", "arguments": map[string]any{"conversation": channel}}))
	items, _ := listed["workflows"].([]any)
	if len(items) != 1 || listed["conversation"] != "#general" {
		t.Fatalf("listed %v", listed)
	}
	if w := items[0].(map[string]any); w["id"] != workflow || w["trigger"] != "command" || w["enabled"] != true {
		t.Errorf("workflow %v", w)
	}
	started := answer(rpc(t, catalog(t), api, nil, "tools/call", map[string]any{"name": "start_workflow", "arguments": map[string]any{
		"workflow": workflow, "text": "today",
	}}))
	if started["run"] != run || started["state"] != "running" || sent["text"] != "today" {
		t.Errorf("started %v, sent %v", started, sent)
	}
}

// A key limited to channels is offered both tools: their operations are
// open to it (x-channels), and the api holds it to its channels.
func TestTheWorkflowToolsReachAKeyLimitedToChannels(t *testing.T) {
	open := 0
	for _, tool := range catalog(t) {
		if (tool.Name == "listWorkflows" || tool.Name == "startWorkflowRun") && tool.Channels {
			open++
		}
	}
	if open != 2 {
		t.Errorf("%d of listWorkflows and startWorkflowRun are open to a key limited to channels", open)
	}
}
