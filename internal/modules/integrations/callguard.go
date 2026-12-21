// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/egress"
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
// workflow whose owner is no longer an admin reaches none (docs/explanation/workflows.md,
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

// prepareCall checks a workflow's call and builds its body for the
// endpoint it goes through, made at its first need.
func (s *Service) prepareCall(ctx context.Context, c Call) (Integration, []byte, error) {
	u, err := CheckURL("url", c.URL)
	if err != nil {
		return Integration{}, nil, err
	}
	if err := s.CheckTarget(ctx, "url", u, c.Privileged); err != nil {
		return Integration{}, nil, err
	}
	e, err := s.endpoint(ctx, c.WorkflowID, u)
	if err != nil {
		return Integration{}, nil, err
	}
	// A copied webhook's row keeps the privilege the release before
	// gave it: a rollback inherits none from the workflow, whose privilege
	// each attempt derives again (CallTarget).
	if e.Privileged != c.Privileged && e.CopiedAt == nil {
		e.Privileged = c.Privileged
		if err := s.p.Store.UpdateIntegration(ctx, e); err != nil {
			return Integration{}, nil, err
		}
	}
	body, err := c.Body(e.ID)
	if err != nil {
		return Integration{}, nil, err
	}
	if len(body) > MaxCallBody {
		return Integration{}, nil, Invalid("body", fmt.Sprintf("at most %d bytes", MaxCallBody))
	}
	return e, body, nil
}

// CallNow sends a workflow's call at once, in the request that waits for
// its answer (a command that works everywhere, as a registered command
// answered): once, without a retry, logged as the command's call was,
// and its outcome returned rather than kept.
func (s *Service) CallNow(ctx context.Context, c Call) (CallOutcome, error) {
	if err := s.RefuseInDemo("a call"); err != nil {
		return CallOutcome{}, err
	}
	e, body, err := s.prepareCall(ctx, c)
	if err != nil {
		return CallOutcome{}, err
	}
	e.Privileged = c.Privileged
	resp, err := s.Send(ctx, e, body, c.ID)
	now := s.p.Now()
	d := Delivery{
		ID: c.ID, IntegrationID: e.ID, Status: egress.DeliveryDelivered, StatusCode: resp.Status, Attempts: 1, CreatedAt: now, UpdatedAt: now,
	}
	out := CallOutcome{Settled: true, Delivered: err == nil, StatusCode: resp.Status, Answer: []byte{}}
	switch {
	case err != nil:
		d.Status, d.Error = egress.DeliveryFailed, egress.Failure(resp.Status, err)
		out.Error = d.Error
	case len(resp.Body) <= MaxAnswer:
		out.Answer = resp.Body
	}
	_, err = s.p.Store.InsertDelivery(ctx, d)
	return out, err
}

// Send POSTs body signed with the integration's secret and, when it has
// one, with its bearer token (ChangeBearer). Only the request carries the
// token: the egress client drops it on a redirect to another host, and
// neither the delivery log nor the audit log holds it.
func (s *Service) Send(ctx context.Context, h Integration, body []byte, deliveryID uuid.UUID) (egress.Response, error) {
	signer, err := s.Signer(ctx, h)
	if err != nil {
		return egress.Response{}, err
	}
	headers, err := egress.Signed(s.p.SecretOf(signer.SecretSalt), body, s.p.Now, deliveryID.String())
	if err != nil {
		return egress.Response{}, err
	}
	auth, err := s.Authorization(ctx, h)
	if err != nil {
		return egress.Response{}, err
	}
	if auth != "" {
		headers["Authorization"] = auth
	}
	// An answer outside 2xx is egress.ErrStatus, which a delivery retries.
	return egress.Accepted(s.p.Sender.Send(ctx, egress.Request{URL: h.URL, Body: body, Headers: headers, Internal: h.Privileged, Receiver: h.ID.String()}))
}
