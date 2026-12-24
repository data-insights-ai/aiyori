// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package triggers

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

// PollEnded starts the runs of the workflows whose poll trigger listens in
// the channel, once per workflow and poll, whoever posted it. One a
// workflow's run posted, or an assistant answering one, starts them one
// deeper than that run
// (docs/explanation/workflows.md, "Loops"). Each reads the poll as what
// acts for it, so it learns what its owner may see of the votes.
func (s *Service) PollEnded(ctx context.Context, channelID, messageID uuid.UUID) error {
	ws, err := s.triggered(ctx, "poll", channelID)
	if err != nil || len(ws) == 0 {
		return err
	}
	depth := 0
	step, err := s.p.Store.StepOf(ctx, messageID)
	if err != nil && !errors.Is(err, workflows.ErrNotFound) {
		return err
	}
	if err == nil {
		depth = step.Depth + 1
	}
	var errs []error
	for _, w := range ws {
		errs = append(errs, s.heardPoll(ctx, w, channelID, messageID, depth))
	}
	return errors.Join(errs...)
}

func (s *Service) heardPoll(ctx context.Context, w workflows.Workflow, channelID, messageID uuid.UUID, depth int) error {
	as, ok, err := s.runs.ActsIn(ctx, w, channelID)
	if err != nil || !ok {
		return err
	}
	m, err := s.p.Chat.Message(as, messageID)
	if runs.Refused(err) {
		return nil
	}
	if err != nil {
		return err
	}
	v := runs.PollOf(m)
	if m.ChannelID != channelID || m.Deleted() || v == nil || v.ClosedAt == nil {
		return nil
	}
	if m.Answer.WorkflowRun != (uuid.UUID{}) {
		if depth, err = s.below(ctx, m.Answer.WorkflowRun); err != nil {
			return err
		}
	}
	data := map[string]string{
		"trigger.message": messageID.String(), "trigger.place": channelID.String(), "trigger.author": m.AuthorID.String(),
	}
	runs.Polled(data, "trigger.", *v)
	_, err = s.runs.Begin(ctx, w, workflows.Started{Trigger: "poll", TriggerKey: "poll:" + messageID.String(), Depth: depth, Data: data})
	return err
}
