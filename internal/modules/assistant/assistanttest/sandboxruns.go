// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
)

// What the api's internal routes read of a running run, as the postgres
// store's queries do: who asked, through the run's confirmation.

// InputOf implements sandbox.InputRuns: the asker of the running run id
// when file is one of its inputs.
func (s *Sandboxes) InputOf(ctx context.Context, id, file uuid.UUID) (sandbox.RunAsker, error) {
	r, c, err := s.running(ctx, id)
	if err != nil || !slices.Contains(r.Inputs, file) {
		return sandbox.RunAsker{}, assistant.ErrNotFound
	}
	return sandbox.RunAsker{RequestedBy: c.Job.RequestedBy, KeyID: c.Job.KeyID, ChannelID: c.Job.ChannelID}, nil
}

// ClaimOutput implements sandbox.OutputRuns: it counts file of the running
// run id within maxFiles when the run may give it.
func (s *Sandboxes) ClaimOutput(ctx context.Context, id uuid.UUID, file sandbox.OutputFile, maxFiles int) (sandbox.OutputClaim, error) {
	r, c, err := s.running(ctx, id)
	if err != nil || !file.Fits(r.Kind, r.OutputNames) {
		return sandbox.OutputClaim{}, assistant.ErrNotFound
	}
	defer s.lock()()
	if s.attached == nil {
		s.attached = map[uuid.UUID]int{}
	}
	if s.attached[id] >= maxFiles {
		return sandbox.OutputClaim{}, assistant.ErrNotFound
	}
	s.attached[id]++
	return sandbox.OutputClaim{Kind: r.Kind, ReplyID: r.Job.ReplyID, AssistantID: c.Job.AssistantID}, nil
}

// KeyRun implements sandbox.KeyRuns: who said yes to the running run id's
// script reading their channel, for this answer's call.
func (s *Sandboxes) KeyRun(ctx context.Context, id uuid.UUID) (sandbox.KeyRun, error) {
	r, c, err := s.running(ctx, id)
	if err != nil || r.ReadConfirmation == (uuid.UUID{}) {
		return sandbox.KeyRun{}, assistant.ErrNotFound
	}
	g, err := s.hooks.Confirmation(ctx, r.ReadConfirmation)
	if err != nil || g.Kind != runs.ConfirmationPerson || g.State != runs.ConfirmationConfirmed || !g.ReadGranted ||
		g.Job.ReplyID != c.Job.ReplyID || g.Call.ID != r.CallID {
		return sandbox.KeyRun{}, assistant.ErrNotFound
	}
	return sandbox.KeyRun{RequestedBy: g.Job.RequestedBy, KeyID: g.Job.KeyID, ChannelID: g.Job.ChannelID, Timeout: r.Resources.Timeout}, nil
}

// CommandRunOf implements workfiles.CommandRuns: the answer, assistant and
// person of the running command id.
func (s *Sandboxes) CommandRunOf(ctx context.Context, id uuid.UUID) (workfiles.CommandRun, error) {
	r, c, err := s.running(ctx, id)
	if err != nil || r.Kind != sandbox.SandboxCommand {
		return workfiles.CommandRun{}, assistant.ErrNotFound
	}
	return workfiles.CommandRun{ReplyID: r.Job.ReplyID, AssistantID: c.Job.AssistantID, RequestedBy: c.Job.RequestedBy}, nil
}

// running is the running run id with its confirmation.
func (s *Sandboxes) running(ctx context.Context, id uuid.UUID) (sandbox.SandboxRun, runs.Confirmation, error) {
	r, err := s.Run(ctx, id)
	if err != nil || r.State != sandbox.SandboxRunning {
		return sandbox.SandboxRun{}, runs.Confirmation{}, assistant.ErrNotFound
	}
	c, err := s.hooks.Confirmation(ctx, r.ConfirmationID)
	return r, c, err
}
