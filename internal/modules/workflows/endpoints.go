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
	"maps"
	"slices"
	"strconv"
	"time"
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
	// Version is the current version, whose calls these are.
	Version int
	HookURL string
	Calls   []CallURL
	// Tools are the connectors' tools its steps call, each once.
	Tools     []definition.Tool
	Confirmed bool
}

// Confirmation is a person's yes to the calls of a version. Asked says
// they named none, so it holds only for the version they were asked about.
type Confirmation struct {
	WorkflowID uuid.UUID
	Version    int
	By         uuid.UUID
	At         time.Time
	Asked      bool
}

// CallURL is a URL a workflow's steps send to.
type CallURL struct {
	URL       string
	BearerSet bool
}

// Privileged reports whether w may reach a host admins listed as
// internal: a workspace workflow, or a channel's an admin owns (docs/explanation/workflows.md,
// "Who it acts for"); a person's own never, as it acts as the person
// alone. owner is the owner as they authenticate now.
func Privileged(w Workflow, owner identity.Principal) bool {
	return w.Workspace() || !w.Personal() && owner.ActsAsAdmin()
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
	privileged := Privileged(Workflow{Scope: r.Scope}, p)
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
	out := Endpoints{Version: w.Version, HookURL: held.HookURL, Calls: []CallURL{}}
	checked := definition.Check(w.Definition)
	for _, u := range checked.URLs {
		if !slices.ContainsFunc(out.Calls, func(c CallURL) bool { return c.URL == u.URL }) {
			out.Calls = append(out.Calls, CallURL{URL: u.URL, BearerSet: held.BearerSet[u.URL]})
		}
	}
	for _, t := range checked.Tools {
		if !slices.ContainsFunc(out.Tools, func(o definition.Tool) bool { return o.ConnectorID == t.ConnectorID && o.Name == t.Name }) {
			out.Tools = append(out.Tools, t)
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
// browser session (docs/explanation/workflows.md, "Autonomy"): its owner's, for a workspace
// workflow the admin's who enabled the version. Its runs that wait for
// it go on. version is the one they saw; nil, from a client that names
// none, holds only for the version they were asked about (Confirmation).
func (s *Service) Confirm(ctx context.Context, id uuid.UUID, version *int) (Workflow, error) {
	w, p, manage, err := s.read(ctx, id)
	if err != nil {
		return Workflow{}, err
	}
	if p.ViaKey() {
		return Workflow{}, fmt.Errorf("%w: a workflow's calls are confirmed in a browser session", ErrForbidden)
	}
	if version != nil && *version < 1 {
		return Workflow{}, fmt.Errorf("%w: version: 1 or more", ErrInvalidInput)
	}
	confirmer, err := s.Confirmer(ctx, w, w.Version)
	if err != nil {
		return Workflow{}, err
	}
	if confirmer != p.UserID || confirmer == (uuid.UUID{}) || w.Workspace() && manage != nil {
		return Workflow{}, fmt.Errorf("%w: only its owner, or the admin who enabled a workspace workflow's version, confirms its calls", ErrForbidden)
	}
	c := Confirmation{WorkflowID: w.ID, Version: w.Version, By: p.UserID, At: s.p.Now(), Asked: version == nil}
	if version != nil {
		c.Version = *version
	}
	if err := s.p.Store.Confirm(ctx, c); err != nil {
		return Workflow{}, err
	}
	s.recordPart(ctx, p, w, "confirmed")
	w.Manageable = manage == nil
	return w, nil
}

// confirmIn confirms a version p wrote or enabled from a browser
// session: writing it there is the confirmation (docs/explanation/workflows.md, "Autonomy").
// The save recorded p as its enabler (Store.Insert, Event.Enables), so a
// confirmation that fails to be written leaves the runs waiting with p
// asked, never silent.
func (s *Service) confirmIn(ctx context.Context, p identity.Principal, w Workflow) error {
	checked := definition.Check(w.Definition)
	if p.ViaKey() || len(checked.URLs)+len(checked.Tools) == 0 {
		return nil
	}
	err := s.p.Store.Confirm(ctx, Confirmation{WorkflowID: w.ID, Version: w.Version, By: p.UserID, At: s.p.Now()})
	if errors.Is(err, ErrStale) {
		return nil // another write replaced it already: nothing is left to confirm
	}
	return err
}

// Confirmer is who may confirm version's calls now: a channel workflow's
// owner, whose rights each run checks anew, a workspace workflow's admin
// who last wrote or enabled the version, while they are an admin; zero
// when nobody may.
func (s *Service) Confirmer(ctx context.Context, w Workflow, version int) (uuid.UUID, error) {
	if !w.Workspace() {
		return w.OwnerID, nil
	}
	by, err := s.p.Store.EnablerOf(ctx, w.ID, version)
	if errors.Is(err, ErrNotFound) || err == nil && by == (uuid.UUID{}) {
		return uuid.UUID{}, nil
	}
	if err != nil {
		return uuid.UUID{}, err
	}
	if still, err := s.actsAsAdmin(ctx, by); err != nil || !still {
		return uuid.UUID{}, err
	}
	return by, nil
}

// Confirmed reports whether version's calls send without asking: the
// upgrade confirmed a copied command's (ByUpgrade), else its confirmer
// did, who still may.
func (s *Service) Confirmed(ctx context.Context, w Workflow, version int) (bool, error) {
	if w.Workspace() {
		by, err := s.p.Store.ConfirmedBy(ctx, w.ID, version)
		if err != nil || slices.Contains(by, ByUpgrade) {
			return err == nil, err
		}
	}
	confirmer, err := s.Confirmer(ctx, w, version)
	if err != nil || confirmer == (uuid.UUID{}) {
		return false, err
	}
	by, err := s.p.Store.ConfirmedBy(ctx, w.ID, version)
	return err == nil && slices.Contains(by, confirmer), err
}

// PrivilegedNow reports whether the workflow id may reach a host admins
// listed as internal as it stands now (integrations asks on each
// attempt of a call): a workspace workflow, or one whose owner is still
// an admin. A person's own workflow, or one that is gone, may not.
func (s *Service) PrivilegedNow(ctx context.Context, id uuid.UUID) (bool, error) {
	w, err := s.p.Store.Workflow(ctx, id)
	switch {
	case errors.Is(err, ErrNotFound):
		return false, nil
	case err != nil:
		return false, err
	case w.Workspace():
		return true, nil
	case w.Personal() || w.OwnerID == (uuid.UUID{}):
		return false, nil
	}
	return s.actsAsAdmin(ctx, w.OwnerID)
}

// actsAsAdmin reports whether userID is an admin now; a disabled or
// erased account is not.
func (s *Service) actsAsAdmin(ctx context.Context, userID uuid.UUID) (bool, error) {
	p, err := s.p.Accounts.PrincipalOf(ctx, userID, uuid.UUID{})
	if identity.Refused(err) {
		return false, nil
	}
	return err == nil && p.ActsAsAdmin(), err
}

// recordPart audits a change of what a workflow holds outside its
// definition, naming the part, never a token or secret.
func (s *Service) recordPart(ctx context.Context, p identity.Principal, w Workflow, part string) {
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.WorkflowChanged, Target: "workflows/" + w.ID.String(), Actor: p.UserID, KeyID: p.KeyID, Outcome: audit.OutcomeSuccess,
		Details: map[string]string{"part": part, "version": strconv.Itoa(w.Version)},
	})
}

// record audits a workflow's change by identifiers only, never its texts;
// more are details of its own.
func (s *Service) record(ctx context.Context, p identity.Principal, action audit.Action, w Workflow, more ...map[string]string) {
	details := map[string]string{"channelId": w.ChannelID.String(), "version": strconv.Itoa(w.Version)}
	if w.Workspace() {
		details = map[string]string{"labelId": w.LabelID.String(), "version": strconv.Itoa(w.Version)}
	}
	if w.Personal() {
		details = map[string]string{"scope": string(ScopePerson), "version": strconv.Itoa(w.Version)}
	}
	for _, m := range more {
		maps.Copy(details, m)
	}
	s.p.Audit.Record(ctx, audit.Entry{
		Action: action, Target: "workflows/" + w.ID.String(), Actor: p.UserID, KeyID: p.KeyID, Outcome: audit.OutcomeSuccess,
		Details: details,
	})
}

// recordChange audits a new version or name, and a change of state.
func (s *Service) recordChange(ctx context.Context, p identity.Principal, before, after Workflow) {
	if before.Version != after.Version || before.Name != after.Name || before.Autonomy != after.Autonomy {
		s.record(ctx, p, audit.WorkflowChanged, after)
	}
	switch {
	case !before.Enabled && after.Enabled:
		s.record(ctx, p, audit.WorkflowEnabled, after)
	case before.Enabled && !after.Enabled:
		s.record(ctx, p, audit.WorkflowPaused, after)
	}
}

// noIntegrations is Integrations without the module, in tests that need
// none: a workflow holds nothing there, and a call is refused.
type noIntegrations struct{}

func (noIntegrations) CheckTarget(context.Context, string, string, bool) error {
	return ErrConflict
}

func (noIntegrations) IssueWorkflowToken(context.Context, uuid.UUID) (integrations.WorkflowHook, error) {
	return integrations.WorkflowHook{}, ErrConflict
}

func (noIntegrations) RotateWorkflowSecret(context.Context, uuid.UUID) (string, error) {
	return "", ErrConflict
}

func (noIntegrations) SetWorkflowBearer(context.Context, uuid.UUID, string, string) (integrations.BearerOutcome, error) {
	return integrations.BearerKept, ErrConflict
}

func (noIntegrations) WorkflowEndpointsOf(context.Context, uuid.UUID) (integrations.WorkflowEndpoints, error) {
	return integrations.WorkflowEndpoints{}, nil
}

func (noIntegrations) RemoveWorkflow(context.Context, uuid.UUID) error { return nil }
