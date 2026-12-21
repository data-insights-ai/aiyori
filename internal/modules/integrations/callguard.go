// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"context"
	"uuid"
)

// What guards a workflow's call beyond its URL: its data sealed at rest,
// and the internal hosts checked again on each attempt.

// A call's body, its answer and a webhook's body hold a run's data, which
// may quote messages, so they are sealed at rest (SECRETS_KEK), each bound
// to its row: what one row holds never opens as another's.

func dataBinding(kind string, id uuid.UUID) []string {
	return []string{"workflow-" + kind, id.String()}
}

// OpenCallBody is what the call d sends to url.
func (s *Service) OpenCallBody(ctx context.Context, d Delivery, url string) ([]byte, error) {
	return s.p.Sealer.Open(ctx, d.Body, callBinding(d.ID, url)...)
}

// callBinding binds a call's body to its id and the URL it was queued
// for: a row whose URL changed since sends nothing, as its body no longer
// opens.
func callBinding(id uuid.UUID, url string) []string {
	return append(dataBinding("call", id), url)
}

// SealAnswer seals what the receiver of the call d answered.
func (s *Service) SealAnswer(ctx context.Context, d Delivery, answer []byte) ([]byte, error) {
	return s.p.Sealer.Seal(ctx, answer, dataBinding("answer", d.ID)...)
}

// WorkflowPrivileges answers whether a workflow may reach a host admins
// listed as internal as it stands now: a workspace workflow, or one whose
// owner is still an admin. The workflows module answers it; it is set at
// start (UseWorkflowPrivileges) because that module needs this one.
type WorkflowPrivileges interface {
	PrivilegedNow(ctx context.Context, workflowID uuid.UUID) (bool, error)
}

type privilegesOf struct{ WorkflowPrivileges }

// UseWorkflowPrivileges sets who answers a call's privilege on each
// attempt.
func (s *Service) UseWorkflowPrivileges(p WorkflowPrivileges) {
	s.privileges.Store(&privilegesOf{p})
}

// CallTarget is whether the endpoint h's call may be sent now, with the
// privilege it is sent with: a retry checks the internal hosts again, so a
// workflow whose owner is no longer an admin reaches none (ADR 0037,
// "Who it acts for").
func (s *Service) CallTarget(ctx context.Context, h Integration) (bool, error) {
	privileged := false
	if p := s.privileges.Load(); p != nil {
		var err error
		if privileged, err = p.PrivilegedNow(ctx, h.Workflow()); err != nil {
			return false, err
		}
	}
	return privileged, s.CheckTarget(ctx, "url", h.URL, privileged)
}
