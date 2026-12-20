// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

// A person's own workflow (ADR 0037, "Identity"): it acts as its person,
// wherever they may act, and marks every message it posts as automation
// on their behalf ("for Ann, by workflow X"). It has no channel and no
// account of its own: its runs belong to the person.

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// personActor is the person who acts for their own workflow, as they
// authenticate now: where channelID is a place (a message's, a new
// member's), once they read it and it is not end-to-end encrypted; a
// direct conversation of theirs is a place, as it is theirs.
func (s *Service) personActor(owner context.Context, channelID uuid.UUID) (context.Context, string, error) {
	if channelID == (uuid.UUID{}) {
		return owner, "", nil
	}
	c, err := s.p.Chat.Channel(owner, channelID)
	if refused(err) || err == nil && c.Encrypted {
		return nil, workflows.ErrorPlaceLost, nil
	}
	if err != nil {
		return nil, "", err
	}
	return owner, "", nil
}

// poster is who posts a step's message in place: a person's workflow's
// person, the message marked as the workflow's (chat.Automation), which
// readers see and which starts no workflow; any other workflow's own
// account (account).
func (s *Service) poster(ctx context.Context, a act, place uuid.UUID, msg *chat.NewMessage) (context.Context, *outcome, error) {
	if !a.w.Personal() {
		return s.account(ctx, a, place)
	}
	msg.Automation = &chat.Automation{WorkflowID: a.w.ID, Name: a.w.Name}
	return a.owner, nil, nil
}

// posterID is who posted a step's messages (poster), so who closes their
// buttons and polls and whom Activity names as asking: a person's
// workflow's person, any other workflow's own account. actorID differs
// for a channel's workflow, whose owner decides but whose account posts.
func posterID(w workflows.Workflow) uuid.UUID {
	if w.Personal() {
		return w.OwnerID
	}
	return w.AccountID
}

// errNoPlace is a step without a place in a run without a channel: a
// person's workflow names every place (validateWorkflow's personPlace),
// so only a definition stored past that check has one, and the step fails.
var errNoPlace = errors.New("workflows: the step names no place, and the run has no channel")

// personOff refuses a run of a person's own workflow while the
// workspace's policy turns them off; a trigger or a schedule starts
// none then either (start, the schedule's round).
func (s *Service) personOff(ctx context.Context, w workflows.Workflow) error {
	if !w.Personal() {
		return nil
	}
	pol, err := s.p.Definitions.ForChannel(ctx, uuid.UUID{})
	if err == nil && !pol.PersonWorkflows {
		err = workflows.ErrPersonWorkflowsOff
	}
	return err
}
