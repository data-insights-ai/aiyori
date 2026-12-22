// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrationstest

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// workflowRows: a workflow's row and endpoints are made once, rotate
// their generation, keep the bodies it received and its calls once, and
// go with the workflow.
func workflowRows(t *testing.T, s integrations.Store) {
	ctx := context.Background()
	wf := uuid.NewV7()
	row := integrations.Integration{
		ID: uuid.NewV7(), Kind: integrations.KindWorkflow, Name: "workflow", WorkflowID: wf, Generation: 1,
		SecretSalt: bytes.Repeat([]byte{1}, 16), TokenHash: bytes.Repeat([]byte{2}, 32), CreatedBy: wf, CreatedAt: now,
	}
	if err := s.InsertWorkflowRow(ctx, row); err != nil {
		t.Fatal(err)
	}
	again := row
	again.ID = uuid.NewV7()
	if err := s.InsertWorkflowRow(ctx, again); err != nil {
		t.Fatal(err)
	}
	got, err := s.WorkflowRow(ctx, wf)
	if err != nil || got.ID != row.ID || got.Generation != 1 {
		t.Fatalf("row %+v, %v", got, err)
	}
	err = s.RotateWorkflowSecret(ctx, wf, 2, bytes.Repeat([]byte{3}, 16))
	if err != nil {
		t.Fatal(err)
	}
	got, err = s.WorkflowRow(ctx, wf)
	if err != nil || got.Generation != 2 || !bytes.Equal(got.SecretSalt, bytes.Repeat([]byte{3}, 16)) {
		t.Errorf("rotated %+v, %v", got, err)
	}

	endpoint := integrations.Integration{
		ID: uuid.NewV7(), Kind: integrations.KindEndpoint, Name: "endpoint", WorkflowID: wf, Generation: 0,
		URL: "https://erp.example.org/", SecretSalt: bytes.Repeat([]byte{1}, 16), CreatedBy: wf, CreatedAt: now,
	}
	if err := s.InsertWorkflowRow(ctx, endpoint); err != nil {
		t.Fatal(err)
	}
	e, err := s.WorkflowEndpoint(ctx, wf, endpoint.URL)
	if err != nil || e.ID != endpoint.ID {
		t.Fatalf("endpoint %+v, %v", e, err)
	}
	listed, err := s.WorkflowEndpoints(ctx, wf)
	if err != nil || len(listed) != 1 {
		t.Errorf("endpoints %+v, %v", listed, err)
	}

	workflowCalls(t, s, wf, endpoint.ID)
}

// workflowCalls: a call is queued once, keeps its body, and goes with the
// workflow, as the bodies it received do.
func workflowCalls(t *testing.T, s integrations.Store, wf, endpointID uuid.UUID) {
	ctx := context.Background()
	call := integrations.Delivery{
		ID: uuid.NewV7(), IntegrationID: endpointID, Status: egress.DeliveryPending, NextAttemptAt: &now,
		CreatedAt: now, UpdatedAt: now, Body: []byte(`{"a":"b"}`),
	}
	queued, err := s.InsertCall(ctx, call)
	if err != nil || !queued {
		t.Fatalf("queued %v, %v", queued, err)
	}
	queued, err = s.InsertCall(ctx, call)
	if err != nil || queued {
		t.Errorf("queued twice %v, %v", queued, err)
	}
	d, err := s.DeliveryByID(ctx, call.ID)
	if err != nil || !bytes.Equal(d.Body, call.Body) || d.Answer != nil {
		t.Errorf("call %+v, %v", d, err)
	}

	received(t, s, wf)

	if err := s.InsertReceived(ctx, integrations.Received{ID: uuid.NewV7(), WorkflowID: wf, Body: []byte(`{}`), CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWorkflowRows(ctx, wf); err != nil {
		t.Fatal(err)
	}
	_, err = s.WorkflowRow(ctx, wf)
	if !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("the row after the deletion: %v", err)
	}
	_, err = s.DeliveryByID(ctx, call.ID)
	if !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("the call after the deletion: %v", err)
	}
}

// received: a body is kept until it is forgotten or too old.
func received(t *testing.T, s integrations.Store, wf uuid.UUID) {
	ctx := context.Background()
	r := integrations.Received{ID: uuid.NewV7(), WorkflowID: wf, Body: []byte(`{"x":1}`), CreatedAt: now}
	if err := s.InsertReceived(ctx, r); err != nil {
		t.Fatal(err)
	}
	kept, err := s.Received(ctx, r.ID)
	if err != nil || !bytes.Equal(kept.Body, r.Body) || kept.WorkflowID != wf {
		t.Errorf("received %+v, %v", kept, err)
	}
	if err := s.DeleteReceived(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.Received(ctx, r.ID)
	if !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("a forgotten body: %v", err)
	}

	old := integrations.Received{ID: uuid.NewV7(), WorkflowID: wf, Body: []byte(`{}`), CreatedAt: now}
	if err := s.InsertReceived(ctx, old); err != nil {
		t.Fatal(err)
	}
	gone, err := s.DeleteReceivedBefore(ctx, now.Add(time.Second))
	if err != nil || gone != 1 {
		t.Errorf("deleted %d, %v", gone, err)
	}
}

// retired marks hook and cmd copied as read, pauses hook and retires cmd.
func retired(t *testing.T, s integrations.Store, hook, cmd integrations.Integration) {
	t.Helper()
	for _, i := range []integrations.Integration{hook, cmd} {
		if marked, err := s.MarkCopiedAsRead(t.Context(), i, now); err != nil || !marked {
			t.Fatalf("mark %s as read: %v %v", i.Kind, marked, err)
		}
	}
	if err := s.PauseCopied(t.Context(), hook.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := s.RetireCopiedCommand(t.Context(), cmd.ID, now); err != nil {
		t.Fatal(err)
	}
}

// copiedRows: a source is marked copied only as read; a retired copied
// command comes back with the visibility it was copied with, and a
// paused copied webhook resumes.
func copiedRows(t *testing.T, s integrations.Store) {
	hook, cmd := webhook(integrations.KindOutgoing, uuid.NewV7(), uuid.NewV7()), command("deploy")
	insert(t, s, hook, cmd)
	edited := cmd
	edited.URL = "https://cmd.example.org/edited"
	if marked, err := s.MarkCopiedAsRead(t.Context(), edited, now); err != nil || marked {
		t.Errorf("marked as read after an edit: %v %v", marked, err)
	}
	handed := hook
	handed.CreatedBy = uuid.NewV7()
	if marked, err := s.MarkCopiedAsRead(t.Context(), handed, now); err != nil || marked {
		t.Errorf("marked as read though another person's now: %v %v", marked, err)
	}
	locked(t, s, hook.ID, nil)
	retired(t, s, hook, cmd)
	locked(t, s, hook.ID, integrations.ErrCopied)
	locked(t, s, uuid.NewV7(), integrations.ErrNotFound)
	resumer := uuid.NewV7()
	endedPauses(t, s, hook.ID, resumer, cmd.ID)
	if err := s.RestoreCopiedCommand(t.Context(), cmd.ID); err != nil {
		t.Fatal(err)
	}
	got, err := s.IntegrationByID(t.Context(), hook.ID)
	if err != nil || got.PausedAt != nil || got.CreatedBy != resumer {
		t.Errorf("the webhook resumed by %v: %+v %v", resumer, got, err)
	}
	got, err = s.IntegrationByID(t.Context(), cmd.ID)
	if err != nil || got.Kind != integrations.KindCommand || got.Visibility != module.SlashPublic || got.WorkflowID != (uuid.UUID{}) {
		t.Errorf("the command restored: %+v %v", got, err)
	}
}

// locked checks that LockUncopied of id gives want.
func locked(t *testing.T, s integrations.Store, id uuid.UUID, want error) {
	t.Helper()
	err := s.LockUncopied(t.Context(), id)
	if !errors.Is(err, want) || (want == nil) != (err == nil) {
		t.Errorf("lock %v: %v; want %v", id, err, want)
	}
}

// endedPauses: a copied webhook's resume (of copied as by) returns its
// pause and whom that told, so the copy settles their notices; a
// command's, which keeps its pause, returns none.
func endedPauses(t *testing.T, s integrations.Store, copied, by, cmd uuid.UUID) {
	ended, err := s.ResumeCopied(t.Context(), copied, by, false, now)
	if err != nil || ended.At == nil || !ended.At.Equal(now) {
		t.Fatalf("the pause ended: %+v %v", ended, err)
	}
	hook := webhook(integrations.KindIncoming, uuid.NewV7(), uuid.NewV7())
	insert(t, s, hook)
	owner := uuid.NewV7()
	paused, err := s.PauseWebhook(t.Context(), hook.ID, now, []uuid.UUID{owner}, hook.CreatedBy)
	if err != nil || !paused {
		t.Fatalf("paused: %v %v", paused, err)
	}
	ended, err = s.ResumeCopied(t.Context(), hook.ID, uuid.NewV7(), false, now)
	if err != nil || ended.At == nil || !ended.At.Equal(now) || !slices.Equal(ended.Told, []uuid.UUID{owner}) {
		t.Errorf("the webhook's pause: %+v %v", ended, err)
	}
	ended, err = s.ResumeCopied(t.Context(), cmd, uuid.NewV7(), false, now)
	if err != nil || ended.At != nil || len(ended.Told) != 0 {
		t.Errorf("a command's: %+v %v", ended, err)
	}
}
