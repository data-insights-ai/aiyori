// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// Asked for a dashboard, an assistant creates the data set, the document
// with its live block and the workflow that fills it, as a draft: nothing
// fills the data set until the person enables it, and then the workflow
// does (docs/explanation/data-sets.md, "Agents build dashboards").
func TestAnAssistantSetsUpADashboard(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	run := w.askHelper(t)
	var set struct {
		ID         uuid.UUID         `json:"dataSetId"`
		LiveBlocks map[string]string `json:"liveBlocks"`
	}
	run.call("create_data_set", map[string]any{"name": "Open tickets", "columns": []any{map[string]any{"name": "open", "type": "number"}}}, &set)
	run.call("create_document", map[string]any{"title": "Support", "markdown": "## Today\n\n" + set.LiveBlocks["number of open"]}, nil)
	var listed struct {
		Documents []struct {
			ID uuid.UUID `json:"documentId"`
		} `json:"documents"`
	}
	run.call("list_documents", map[string]any{}, &listed)
	if len(listed.Documents) != 1 {
		t.Fatalf("documents %+v", listed)
	}
	read := run.call("read_document", map[string]any{"documentId": listed.Documents[0].ID}, nil)
	if !strings.Contains(read, "aiyori:live/data") || !strings.Contains(read, "listDataSetRows") || !strings.Contains(read, set.ID.String()) {
		t.Errorf("no live block in %s", read)
	}
	run.call("propose_workflow", map[string]any{"name": "Fill tickets", "scope": "channel", "channel": w.allowed, "definition": map[string]any{
		"trigger": map[string]any{"kind": "schedule", "everyMinutes": 60},
		"steps":   []any{map[string]any{"id": "fill", "kind": "dataset", "dataSet": set.ID, "cells": map[string]any{"open": "7"}}},
	}}, nil)

	if n := w.fillers(t, set.ID); n != 0 {
		t.Errorf("%d workflows fill the data set before anyone enabled one", n)
	}
	var drafts api.WorkflowList
	w.read(t, "/workflows?channelId="+w.allowed.String(), &drafts)
	if len(drafts.Items) != 1 || drafts.Items[0].Proposal == nil || drafts.Items[0].Enabled {
		t.Fatalf("workflows %+v", drafts.Items)
	}
	rec := w.call(t, http.MethodPatch, "/workflows/"+drafts.Items[0].Id.String(), `{"version":1,"enabled":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable: %d %s", rec.Code, rec.Body)
	}
	if n := w.fillers(t, set.ID); n != 1 {
		t.Errorf("%d workflows fill the data set once it is enabled", n)
	}
}

// helperRun is a run of an assistant the owner asked in the key's channel,
// with the tools of every module.
type helperRun struct {
	t     *testing.T
	tools module.AssistantToolSources
	at    module.AssistantToolContext
}

// askHelper adds an assistant to the key's channel, which answers the owner
// there.
func (w keyWorld) askHelper(t *testing.T) helperRun {
	t.Helper()
	helper := uuid.NewV7()
	if err := w.accounts.InsertUser(t.Context(), identity.User{ID: helper, Kind: identity.KindAssistant, DisplayName: "Helper",
		Role: identity.RoleMember, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	owner := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.owner, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	if _, err := w.app.chatParts.Channels.AddMember(owner, w.allowed, helper); err != nil {
		t.Fatal(err)
	}
	assistant := identity.WithPrincipal(t.Context(), identity.Principal{UserID: helper, Role: identity.RoleMember})
	answer, err := w.app.chatParts.Messages.Post(assistant, w.allowed, chat.NewMessage{Markdown: "On it."})
	if err != nil {
		t.Fatal(err)
	}
	return runWith(t, w.app.features, module.AssistantToolContext{RunID: answer.ID, PersonID: w.owner, AssistantID: helper, ChannelID: w.allowed})
}

// runWith is the run at, with the tools of the modules built.
func runWith(t *testing.T, built []module.Built, at module.AssistantToolContext) helperRun {
	t.Helper()
	run := helperRun{t: t, at: at}
	for _, b := range built {
		if b.AssistantTools != nil {
			run.tools = append(run.tools, b.AssistantTools)
		}
	}
	return run
}

// call calls a tool the run is offered and reads its answer into out, when
// there is one to read.
func (r helperRun) call(name string, input, out any) string {
	r.t.Helper()
	offer, err := r.tools.Tools(r.t.Context(), r.at)
	if err != nil || !slices.ContainsFunc(offer.Tools, func(tool module.AssistantTool) bool { return tool.Name == name }) {
		r.t.Fatalf("%s is not offered: %v", name, err)
	}
	raw, err := json.Marshal(input)
	if err != nil {
		r.t.Fatal(err)
	}
	res, err := r.tools.Call(r.t.Context(), r.at, name, jsontext.Value(raw))
	if err != nil {
		r.t.Fatalf("%s: %v", name, err)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(res.Text), out); err != nil {
			r.t.Fatalf("%s: %v in %s", name, err, res.Text)
		}
	}
	return res.Text
}

// fillers is how many workflows fill a data set.
func (w keyWorld) fillers(t *testing.T, id uuid.UUID) int {
	t.Helper()
	var d api.DataSet
	w.read(t, "/data-sets/"+id.String(), &d)
	if d.Workflows == nil {
		return 0
	}
	return len(*d.Workflows)
}

// read gets a path with the world's key into out.
func (w keyWorld) read(t *testing.T, path string, out any) {
	t.Helper()
	rec := w.call(t, http.MethodGet, path, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
		t.Fatal(err)
	}
}
