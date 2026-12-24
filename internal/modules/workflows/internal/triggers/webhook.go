// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package triggers

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
)

// WebhookReceived starts the runs of the workflow whose webhook trigger
// took the body receivedID (integrations' webhook.received): one in a
// channel's workflow's channel, once its owner may act there, one in each
// channel a workspace workflow's label is on. The body's fields are
// values of the run as text (trigger.body.<field>) and never name a
// target (docs/explanation/workflows.md, "Data fills text, never targets"). It may run again:
// a body starts one run per channel, and is forgotten once they started.
func (s *Service) WebhookReceived(ctx context.Context, workflowID, receivedID uuid.UUID) error {
	body, err := s.p.Calls.ReceivedBody(ctx, receivedID)
	if errors.Is(err, integrations.ErrNotFound) {
		return nil // forgotten after its runs started
	}
	if err != nil {
		return err
	}
	if body.WorkflowID == workflowID {
		if err := s.startFromWebhook(ctx, workflowID, receivedID, body.Body); err != nil {
			return err
		}
	}
	return s.p.Calls.ForgetReceived(ctx, receivedID)
}

func (s *Service) startFromWebhook(ctx context.Context, workflowID, receivedID uuid.UUID, body []byte) error {
	w, err := s.p.Store.Workflow(ctx, workflowID)
	if errors.Is(err, workflows.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	prog, err := engine.Parse(w.Definition)
	if err != nil || !w.Acts() || prog.TriggerKind() != "webhook" {
		return nil //nolint:nilerr // a disabled workflow, or one whose trigger changed, takes the body and starts nothing
	}
	st := workflows.Started{Trigger: "webhook", TriggerKey: "webhook:" + receivedID.String(), Data: definition.OpenValues("trigger.body", body)}
	if w.Personal() {
		// No channel: its person's run, each step checking its place.
		_, err := s.runs.Begin(ctx, w, st)
		return err
	}
	if !w.Workspace() {
		if _, ok, err := s.runs.ActsIn(ctx, w, w.ChannelID); err != nil || !ok {
			return err
		}
		_, err := s.runs.Begin(ctx, w, st)
		return err
	}
	if s.p.Labels == nil {
		return nil
	}
	places, err := s.p.Labels.Places(ctx, w.LabelID)
	if err != nil {
		return err
	}
	var errs []error
	for _, channelID := range places {
		paused, err := s.p.Store.PausedIn(ctx, w.ID, channelID)
		if err == nil && !paused {
			_, err = s.runs.Begin(ctx, w.InChannel(channelID), st)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
