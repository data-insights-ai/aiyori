// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

// What a workflow holds in the integrations module (ADR 0037,
// Consequences): its webhook trigger's token, its signing secret, the
// bearer tokens of the URLs it calls, and the confirmation in a browser
// session that lets its calls send without asking ("Autonomy").

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// Integrations keeps a workflow's secrets for it; the integrations
// module's service answers it, checking no caller.
type Integrations interface {
	// CheckTarget refuses a URL a call may not reach: http to a host
	// nobody listed, or a listed internal host unless privileged
	// (integrations.TargetRefused).
	CheckTarget(ctx context.Context, field, raw string, privileged bool) error
	IssueWorkflowToken(ctx context.Context, workflowID uuid.UUID) (integrations.WorkflowHook, error)
	RotateWorkflowSecret(ctx context.Context, workflowID uuid.UUID) (string, error)
	SetWorkflowBearer(ctx context.Context, workflowID uuid.UUID, url, token string) (integrations.BearerOutcome, error)
	WorkflowEndpointsOf(ctx context.Context, workflowID uuid.UUID) (integrations.WorkflowEndpoints, error)
	RemoveWorkflow(ctx context.Context, workflowID uuid.UUID) error
}

// Endpoints is what a workflow holds outside its definition: its
// webhook's URL once a token was issued (without the token), each URL
// its steps call or send answers to with whether a bearer token is set,
// and whether its current version may call without asking (Confirmed).
type Endpoints struct {
	HookURL   string
	Calls     []CallURL
	Confirmed bool
}

// CallURL is a URL a workflow's steps send to.
type CallURL struct {
	URL       string
	BearerSet bool
}

// Privileged reports whether w may reach a host admins listed as
// internal: a workspace workflow, or one an admin owns (ADR 0037, "Who it
// acts for"). owner is the owner as they authenticate now.
func Privileged(w Workflow, owner identity.Principal) bool {
	return w.Workspace() || owner.ActsAsAdmin()
}

// checkURLs checks the hosts of the URLs a definition calls, as the
// workflow's writer, who becomes its owner, would reach them.
func (s *Service) checkURLs(ctx context.Context, r Request, checked definition.Checked) ([]Problem, error) {
	if len(checked.URLs) == 0 {
		return nil, nil
	}
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	privileged := r.Scope == ScopeWorkspace || p.ActsAsAdmin()
	var out []Problem
	for _, u := range checked.URLs {
		err := s.p.Integrations.CheckTarget(ctx, u.Path, u.URL, privileged)
		var refused *integrations.TargetRefused
		switch {
		case errors.As(err, &refused) && refused.Listed:
			out = append(out, problem("/definition"+u.Path, definition.CodeInternalHost, nil))
		case errors.As(err, &refused):
			out = append(out, problem("/definition"+u.Path, definition.CodeHTTPS, nil))
		case err != nil:
			return nil, err
		}
	}
	return out, nil
}

// managed is a workflow the caller manages.
func (s *Service) managed(ctx context.Context, id uuid.UUID) (Workflow, identity.Principal, error) {
	w, p, manage, err := s.read(ctx, id)
	if err == nil && manage != nil {
		err = manage
	}
	return w, p, err
}

// EndpointsOf is what a workflow the caller manages holds outside its
// definition.
func (s *Service) EndpointsOf(ctx context.Context, id uuid.UUID) (Endpoints, error) {
	w, _, err := s.managed(ctx, id)
	if err != nil {
		return Endpoints{}, err
	}
	return s.endpoints(ctx, w)
}

func (s *Service) endpoints(ctx context.Context, w Workflow) (Endpoints, error) {
	held, err := s.p.Integrations.WorkflowEndpointsOf(ctx, w.ID)
	if err != nil {
		return Endpoints{}, err
	}
	out := Endpoints{HookURL: held.HookURL, Calls: []CallURL{}}
	for _, u := range definition.Check(w.Definition).URLs {
		if !slices.ContainsFunc(out.Calls, func(c CallURL) bool { return c.URL == u.URL }) {
			out.Calls = append(out.Calls, CallURL{URL: u.URL, BearerSet: held.BearerSet[u.URL]})
		}
	}
	out.Confirmed, err = s.Confirmed(ctx, w, w.Version)
	return out, err
}

// IssueWebhookToken gives a workflow with a webhook trigger, which the
// caller manages, a new token; the URL with it is shown once.
func (s *Service) IssueWebhookToken(ctx context.Context, id uuid.UUID) (integrations.WorkflowHook, error) {
	w, p, err := s.managed(ctx, id)
	if err != nil {
		return integrations.WorkflowHook{}, err
	}
	if definition.TriggerKindOf(w.Definition) != "webhook" {
		return integrations.WorkflowHook{}, fmt.Errorf("%w: the workflow has no webhook trigger", ErrConflict)
	}
	hook, err := s.p.Integrations.IssueWorkflowToken(ctx, w.ID)
	if err == nil {
		s.recordPart(ctx, p, w, "webhookToken")
	}
	return hook, err
}

// RotateSigningSecret gives a workflow the caller manages a new signing
// secret, shown once; its calls sign with it from now on.
func (s *Service) RotateSigningSecret(ctx context.Context, id uuid.UUID) (string, error) {
	w, p, err := s.managed(ctx, id)
	if err != nil {
		return "", err
	}
	secret, err := s.p.Integrations.RotateWorkflowSecret(ctx, w.ID)
	if err == nil {
		s.recordPart(ctx, p, w, "signingSecret")
	}
	return secret, err
}

// SetBearerToken sets the bearer token a workflow the caller manages
// sends to one of the URLs its steps name ("" removes it), sealed to
// that URL.
func (s *Service) SetBearerToken(ctx context.Context, id uuid.UUID, url, token string) (Endpoints, error) {
	w, p, err := s.managed(ctx, id)
	if err != nil {
		return Endpoints{}, err
	}
	if !slices.ContainsFunc(definition.Check(w.Definition).URLs, func(u definition.URL) bool { return u.URL == url }) {
		return Endpoints{}, fmt.Errorf("%w: url: a URL the workflow's steps send to", ErrInvalidInput)
	}
	out, err := s.p.Integrations.SetWorkflowBearer(ctx, w.ID, url, token)
	if errors.Is(err, integrations.ErrInvalidInput) {
		return Endpoints{}, fmt.Errorf("%w: bearerToken: at most 4096 visible ASCII characters without spaces", ErrInvalidInput)
	}
	if err != nil {
		return Endpoints{}, err
	}
	if out != integrations.BearerKept {
		s.recordPart(ctx, p, w, "bearerToken")
	}
	return s.endpoints(ctx, w)
}

// Confirm lets the current version's calls send without asking, from a
// browser session (ADR 0037, "Autonomy"): its owner's, for a workspace
// workflow an admin's. Its runs that wait for it go on.
func (s *Service) Confirm(ctx context.Context, id uuid.UUID) (Workflow, error) {
	w, p, manage, err := s.read(ctx, id)
	switch {
	case err != nil:
		return Workflow{}, err
	case p.ViaKey():
		return Workflow{}, fmt.Errorf("%w: a workflow's calls are confirmed in a browser session", ErrForbidden)
	case w.Workspace() && manage == nil, !w.Workspace() && w.OwnerID == p.UserID:
	default:
		return Workflow{}, fmt.Errorf("%w: only its owner confirms a workflow's calls", ErrForbidden)
	}
	if err := s.p.Store.Confirm(ctx, w.ID, w.Version, p.UserID, s.p.Now()); err != nil {
		return Workflow{}, err
	}
	s.recordPart(ctx, p, w, "confirmed")
	w.Manageable = manage == nil
	return w, nil
}

// confirmIn confirms a version p wrote or enabled from a browser session:
// writing it there is the confirmation (ADR 0037, "Autonomy").
func (s *Service) confirmIn(ctx context.Context, p identity.Principal, w Workflow) error {
	if p.ViaKey() || len(definition.Check(w.Definition).URLs) == 0 {
		return nil
	}
	return s.p.Store.Confirm(ctx, w.ID, w.Version, p.UserID, s.p.Now())
}

// Confirmed reports whether version's calls send without asking: its
// owner confirmed it, or for a workspace workflow an admin did.
func (s *Service) Confirmed(ctx context.Context, w Workflow, version int) (bool, error) {
	by, err := s.p.Store.ConfirmedBy(ctx, w.ID, version)
	if err != nil || w.Workspace() {
		return len(by) > 0, err
	}
	return slices.Contains(by, w.OwnerID) && w.OwnerID != (uuid.UUID{}), nil
}

// recordPart audits a change of what a workflow holds outside its
// definition, naming the part, never a token or secret.
func (s *Service) recordPart(ctx context.Context, p identity.Principal, w Workflow, part string) {
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.WorkflowChanged, Target: "workflows/" + w.ID.String(), Actor: p.UserID, KeyID: p.KeyID, Outcome: audit.OutcomeSuccess,
		Details: map[string]string{"part": part, "version": strconv.Itoa(w.Version)},
	})
}
