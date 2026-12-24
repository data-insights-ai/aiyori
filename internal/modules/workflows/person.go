// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

// A person's side of the module. Their own workflows (docs/explanation/workflows.md, "Who
// creates, sees and runs", scope person): every member creates, reads
// and changes their own, and nobody else sees them, admins included.
// Such a workflow has no channel: it acts as its person wherever they
// may act, names each place it acts in, and its runs belong to the
// person. And their personal data (ADR 0016): the export and the erasure.

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// ListOwn returns the caller's own workflows, oldest first: one page, as
// a person holds at most the policy's workflows. A key limited to
// channels gets none, as it reaches no workflow without a channel.
func (s *Service) ListOwn(ctx context.Context) ([]Workflow, error) {
	p, err := s.person(ctx)
	if err != nil {
		return nil, err
	}
	if p.Limited() {
		return []Workflow{}, nil
	}
	out, err := s.p.Store.PersonWorkflows(ctx, p.UserID)
	for i := range out {
		out[i].Manageable = true
	}
	return out, err
}

// person is the caller when they are a person and no guest: only a
// member keeps workflows of their own, which act as them. An assistant
// or another service account acts for someone else, and has no personal
// side to pay; a guest owns no workflow.
func (s *Service) person(ctx context.Context) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return p, err
	}
	if p.Role == identity.RoleGuest {
		return p, fmt.Errorf("%w: a guest owns no workflow", ErrForbidden)
	}
	kinds, err := s.p.Accounts.Kinds(ctx, []uuid.UUID{p.UserID})
	if err != nil {
		return p, err
	}
	if kinds[p.UserID] != identity.KindPerson {
		return p, ErrForbidden
	}
	return p, nil
}

// readOwn is a person's workflow for its person alone, who manages it;
// anyone else, an admin too, finds none.
func readOwn(p identity.Principal, w Workflow) (Workflow, error) {
	if p.UserID != w.OwnerID || p.Limited() {
		return Workflow{}, ErrNotFound
	}
	return w, nil
}

// checkPerson checks what a person's workflow names: no channel and no
// label, a place on every trigger and step that acts in one, since it
// has no channel to stand in for an empty one, and no slash command,
// which is a channel's. The caller must be a person.
func (s *Service) checkPerson(ctx context.Context, r Request, checked definition.Checked) ([]Problem, error) {
	if _, err := s.person(ctx); err != nil {
		return nil, err
	}
	var out []Problem
	if r.ChannelID != (uuid.UUID{}) {
		out = append(out, problem("/channelId", definition.CodeScopeField, definition.Params{"scope": ScopeChannel}))
	}
	if r.LabelID != (uuid.UUID{}) {
		out = append(out, problem("/labelId", definition.CodeScopeField, definition.Params{"scope": ScopeWorkspace}))
	}
	for _, path := range checked.Unplaced {
		out = append(out, problem("/definition"+path, definition.CodePersonPlace, nil))
	}
	if definition.CommandOf(r.Definition) != "" {
		out = append(out, problem(commandPath, definition.CodePersonCommand, nil))
	}
	return out, nil
}

// personalPayers are a person's workflow's agent steps, each paid by
// the personal side of its owner (docs/explanation/workflows.md, "Billing").
func personalPayers(c definition.Checked) []Payer {
	out := make([]Payer, 0, len(c.AgentSteps))
	for _, id := range c.AgentSteps {
		out = append(out, Payer{StepID: id, Side: SidePersonal})
	}
	return out
}

// ErrPersonWorkflowsOff is the workspace's policy turning people's own
// workflows off: none is created, written, enabled or started.
var ErrPersonWorkflowsOff = fmt.Errorf("%w: the workspace's policy turned people's own workflows off", ErrForbidden)

// personPolicy is the policy that holds for a person's own workflow once
// it lets people keep theirs.
func (s *Service) personPolicy(ctx context.Context) (Policy, error) {
	pol, err := s.ForChannel(ctx, uuid.UUID{})
	if err == nil && !pol.PersonWorkflows {
		err = ErrPersonWorkflowsOff
	}
	return pol, err
}

// PersonalData is what the module keeps of a person for their export
// (docs/adr/0016-retention-and-personal-data.md): the workflows they own
// and the versions they wrote, which erasure unnames.
func (s *Service) PersonalData(ctx context.Context, userID uuid.UUID) (PersonalData, error) {
	owned, err := s.p.Store.OwnedBy(ctx, userID)
	if err != nil {
		return PersonalData{}, err
	}
	written, err := s.p.Store.VersionsBy(ctx, userID)
	if err != nil {
		return PersonalData{}, err
	}
	return PersonalData{Workflows: owned, Versions: written}, nil
}

// ErasePerson deletes the person's own workflows with their runs, which
// go with the account (docs/explanation/workflows.md, "Identity"), pauses the channels'
// workflows they own, which are their channels' and stay, and takes the
// person's id off them and off the versions they wrote. A workflow
// without owner acts for nobody until a manager enables it again and
// becomes its owner.
func (s *Service) ErasePerson(ctx context.Context, userID uuid.UUID) error {
	// Paused first as those of a disabled account, so the channels' other
	// owners hear that a workflow waits for one of them.
	owned, err := s.p.Store.OwnedBy(ctx, userID)
	if err != nil {
		return err
	}
	for _, w := range owned {
		if w.Personal() {
			// It goes with the account, and so does what it fills.
			if s.p.DataSets != nil {
				if err := s.p.DataSets.Disconnect(ctx, w.ID); err != nil {
					return err
				}
			}
			continue
		}
		if err := s.Pause(ctx, w, ErrorOwnerLost, s.p.Now()); err != nil {
			return err
		}
	}
	paused, deleted, err := s.p.Store.ErasePerson(ctx, userID, s.p.Now(), s.p.Held)
	if err != nil {
		return err
	}
	for _, w := range paused {
		s.record(ctx, identity.Principal{}, audit.WorkflowPaused, w)
	}
	for _, w := range deleted {
		s.record(ctx, identity.Principal{}, audit.WorkflowDeleted, w)
	}
	return nil
}
