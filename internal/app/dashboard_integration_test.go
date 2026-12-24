// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identitypostgres "github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// Enabling a draft that fills a data set connects it on the real schema, in
// the transaction that makes it a workflow: both modules' rows are there,
// the draft is gone, and before that nothing filled the data set.
func TestEnablingADraftConnectsItsDataSet(t *testing.T) {
	pool, _ := serveRole(t)
	w := complianceOn(t, pool, time.Now)
	owner, helper := person(t, pool, identity.RoleMember), uuid.NewV7()
	if err := identitypostgres.NewStore(pool).InsertUser(t.Context(), identity.User{
		ID: helper, Kind: identity.KindAssistant, DisplayName: "Helper", Initials: "HE", Role: identity.RoleMember,
		Handle: slices.Repeat(helper[:], 2), CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	ada := as(owner, identity.RoleMember)
	general := must(w.parts.Channels.CreateChannel(ada, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)
	must(w.parts.Channels.AddMember(ada, general.ID, helper))(t)
	answer := must(w.parts.Messages.Post(as(helper, identity.RoleMember), general.ID, chat.NewMessage{Markdown: "On it."}))(t)
	run := runWith(t, w.built, module.AssistantToolContext{RunID: answer.ID, PersonID: owner, AssistantID: helper, ChannelID: general.ID})

	var set struct {
		ID uuid.UUID `json:"dataSetId"`
	}
	run.call("create_data_set", map[string]any{"name": "Open tickets", "columns": []any{map[string]any{"name": "open", "type": "number"}}}, &set)
	run.call("propose_workflow", map[string]any{"name": "Fill tickets", "scope": "channel", "channel": general.ID, "definition": map[string]any{
		"trigger": map[string]any{"kind": "schedule", "everyMinutes": 60},
		"steps":   []any{map[string]any{"id": "fill", "kind": "dataset", "dataSet": set.ID, "cells": map[string]any{"open": "7"}}},
	}}, nil)
	var draft uuid.UUID
	if err := pool.Pool().QueryRow(t.Context(), `SELECT id FROM workflows.drafts WHERE person_id = $1`, owner).Scan(&draft); err != nil {
		t.Fatal(err)
	}
	state := func() (drafts, made, filling int) {
		t.Helper()
		err := pool.Pool().QueryRow(t.Context(), `SELECT (SELECT count(*) FROM workflows.drafts),
			(SELECT count(*) FROM workflows.workflows WHERE id = $1 AND enabled),
			(SELECT count(*) FROM datasets.fillers WHERE data_set_id = $2 AND workflow_id = $1 AND agreed_by = $3)`,
			draft, set.ID, owner).Scan(&drafts, &made, &filling)
		if err != nil {
			t.Fatal(err)
		}
		return drafts, made, filling
	}
	if drafts, made, filling := state(); drafts != 1 || made != 0 || filling != 0 {
		t.Errorf("proposed: %d drafts, %d workflows, %d fill the data set", drafts, made, filling)
	}
	enabled := true
	res := must(workflowsOps(t, w.built).UpdateWorkflow(ada, api.UpdateWorkflowRequestObject{
		WorkflowId: api.WorkflowId(draft), Body: &api.WorkflowChange{Version: 1, Enabled: &enabled},
	}))(t)
	if _, ok := res.(api.UpdateWorkflow200JSONResponse); !ok {
		t.Fatalf("enable: %+v", res)
	}
	if drafts, made, filling := state(); drafts != 0 || made != 1 || filling != 1 {
		t.Errorf("enabled: %d drafts, %d workflows, %d fill the data set; want the workflow alone, filling it", drafts, made, filling)
	}
}
