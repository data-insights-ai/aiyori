// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"encoding/json/v2"
	"maps"
	"net/http"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// workflowsUnscoped are the workflows' operations that name no channel in
// their path: the catalog is the same for every channel; a listing,
// a creation and a check name the other channel and do not find it.
var workflowsUnscoped = map[string]int{
	"ListWorkflowKinds": http.StatusOK, "ListWorkflows": http.StatusNotFound,
	"CreateWorkflow": http.StatusNotFound, "ValidateWorkflow": http.StatusNotFound,
}

// withWorkflows creates a workflow of the other channel and adds its id
// and the bodies of the workflows' operations to the walk's.
func (w *keyWorld) withWorkflows(t *testing.T, ids, bodies map[string]string) {
	t.Helper()
	request := `{"scope":"channel","channelId":"` + w.other.String() + `","name":"Welcome",` +
		`"definition":{"trigger":{"kind":"member"},"steps":[{"id":"hi","kind":"post","text":"Welcome {{trigger.member}}."}]}}`
	rec := w.callWith(t, w.fullKey(t), http.MethodPost, "/workflows", request)
	var created api.Workflow
	if err := json.Unmarshal(rec.Body.Bytes(), &created); rec.Code != http.StatusCreated || err != nil {
		t.Fatalf("create a workflow: %d %s, %v", rec.Code, rec.Body, err)
	}
	ids["{workflowId}"] = uuid.UUID(created.Id).String()
	maps.Copy(bodies, map[string]string{
		"CreateWorkflow": request, "ValidateWorkflow": request, "UpdateWorkflow": `{"version":1,"enabled":false}`,
		"SetChannelUpkeep":         `{"agentId":"` + uuid.NewV7().String() + `"}`,
		"SetChannelWorkflowLimits": `{"version":0,"limits":{"runsPerHour":1}}`,
	})
}
