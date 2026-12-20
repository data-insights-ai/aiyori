// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// A workflow hears an outside system and calls one through this module
// (ADR 0037, Consequences), which keeps the secrets, the signing, the
// egress guard and the delivery log for it. A workflow has a row of its
// own (KindWorkflow: its webhook trigger's token as SHA-256 and the
// generation of its signing secret) and one per URL it calls
// (KindEndpoint: the URL and its sealed bearer token). The workflows
// module decides who may do what: these methods check no caller.

// The bounds of what a workflow sends and gets.
const (
	// MaxReceived is the largest body a webhook trigger takes, as the
	// route's x-body-limit.
	MaxReceived = 256 << 10
	// MaxCallBody is the largest body a call sends.
	MaxCallBody = 256 << 10
	// MaxAnswer is the most of a call's answer kept for its step.
	MaxAnswer = 64 << 10
)

// The module events of a workflow's webhook and calls, on
// identity.ServerTopic alone, which no browser follows: the workflows
// module hears them (module.Provides.Emits). Each carries ids only.
const (
	// WebhookReceived: a webhook trigger's POST was taken; its body waits
	// for the workflows module (Received).
	WebhookReceived = "webhook.received"
	// CallSettled: a call's delivery was delivered or failed for good;
	// its step reads the outcome (CallOutcome).
	CallSettled = "call.settled"
)

// WorkflowStore keeps a workflow's rows, the bodies its webhook trigger
// received and its calls; part of Store.
type WorkflowStore interface {
	// WorkflowRow is the workflow's own row; ErrNotFound before it has one.
	WorkflowRow(ctx context.Context, workflowID uuid.UUID) (Integration, error)
	// WorkflowEndpoint is the workflow's row for url; ErrNotFound before
	// it has one. WorkflowEndpoints lists them by URL.
	WorkflowEndpoint(ctx context.Context, workflowID uuid.UUID, url string) (Integration, error)
	WorkflowEndpoints(ctx context.Context, workflowID uuid.UUID) ([]Integration, error)
	// InsertWorkflowRow stores a workflow's row or endpoint unless one of
	// its kind (and URL) is there already, which stays.
	InsertWorkflowRow(ctx context.Context, i Integration) error
	// RotateWorkflowSecret stores the generation of the workflow's
	// signing secret and the salt derived with it.
	RotateWorkflowSecret(ctx context.Context, workflowID uuid.UUID, generation int, salt []byte) error
	// DeleteWorkflowRows removes the workflow's rows with their
	// deliveries and the bodies it received.
	DeleteWorkflowRows(ctx context.Context, workflowID uuid.UUID) error
	InsertReceived(ctx context.Context, r Received) error
	Received(ctx context.Context, id uuid.UUID) (Received, error)
	DeleteReceived(ctx context.Context, id uuid.UUID) error
	// DeleteReceivedBefore removes the bodies nobody took, received before t.
	DeleteReceivedBefore(ctx context.Context, t time.Time) (int64, error)
	// InsertCall queues a call; false when its id was queued before.
	InsertCall(ctx context.Context, d Delivery) (bool, error)
	DeliveryByID(ctx context.Context, id uuid.UUID) (Delivery, error)
}

// Received is a webhook trigger's body as the POST sent it.
type Received struct {
	ID         uuid.UUID
	WorkflowID uuid.UUID
	Body       []byte
	CreatedAt  time.Time
}

// WorkflowHook is a workflow's webhook URL with its new token, shown once.
type WorkflowHook struct {
	URL   string
	Token string
}

// WorkflowEndpoints is what a workflow holds here: its webhook's URL
// without the token, once one was issued, and the URLs it calls with
// whether each has a bearer token.
type WorkflowEndpoints struct {
	HookURL   string
	BearerSet map[string]bool
}

// Call is a request a workflow's call step sends. ID is the delivery's,
// the step's effect id, so a step that runs twice sends once. Body builds
// what is sent for the endpoint the call goes through (its id is the
// payload's webhookId). Privileged lets it reach a host admins listed as
// internal: a workflow an admin owns, or a workspace workflow.
type Call struct {
	ID         uuid.UUID
	WorkflowID uuid.UUID
	URL        string
	Privileged bool
	Body       func(endpointID uuid.UUID) ([]byte, error)
}

// CallOutcome is how a call ended: Settled once delivered or failed for
// good, with the receiver's status and answer.
type CallOutcome struct {
	Settled    bool
	Delivered  bool
	StatusCode int
	Answer     []byte
	Error      string
}

// WorkflowSalt is what a workflow's signing secret is derived from with
// INTEGRATION_KEY (Deps.SecretOf): its id and the generation rotating
// counts up, so the database holds no secret and nothing random to steal.
func WorkflowSalt(workflowID uuid.UUID, generation int) []byte {
	sum := sha256.Sum256(fmt.Appendf(nil, "aiyori/workflow-signing/%s/%d", workflowID, generation))
	return sum[:16]
}

// workflowRow is the workflow's own row, made at its first need.
func (s *Service) workflowRow(ctx context.Context, workflowID uuid.UUID) (Integration, error) {
	i, err := s.p.Store.WorkflowRow(ctx, workflowID)
	if !errors.Is(err, ErrNotFound) {
		return i, err
	}
	// The row names the workflow as its creator: the workflow's versions
	// name the people who wrote them, and an erasure finds none here.
	err = s.p.Store.InsertWorkflowRow(ctx, Integration{
		ID: uuid.NewV7(), Kind: KindWorkflow, Name: "workflow", WorkflowID: workflowID, CreatedBy: workflowID,
		CreatedAt: s.p.Now(), SecretSalt: WorkflowSalt(workflowID, 0),
	})
	if err != nil {
		return Integration{}, err
	}
	return s.p.Store.WorkflowRow(ctx, workflowID)
}

// IssueWorkflowToken gives a workflow's webhook trigger a new token,
// which replaces the one before; the URL with it is shown once.
func (s *Service) IssueWorkflowToken(ctx context.Context, workflowID uuid.UUID) (WorkflowHook, error) {
	i, err := s.workflowRow(ctx, workflowID)
	if err != nil {
		return WorkflowHook{}, err
	}
	token, hash, err := newToken(s.p.Random)
	if err != nil {
		return WorkflowHook{}, err
	}
	if err := s.p.Store.UpdateSecret(ctx, i.ID, hash, i.SecretSalt); err != nil {
		return WorkflowHook{}, err
	}
	return WorkflowHook{URL: s.workflowHookURL(workflowID) + "?token=" + token, Token: token}, nil
}

// RotateWorkflowSecret counts a workflow's generation up and returns the
// signing secret derived with it, shown once; every call signs with it
// from now on, the queued ones too.
func (s *Service) RotateWorkflowSecret(ctx context.Context, workflowID uuid.UUID) (string, error) {
	i, err := s.workflowRow(ctx, workflowID)
	if err != nil {
		return "", err
	}
	salt := WorkflowSalt(workflowID, i.Generation+1)
	if err := s.p.Store.RotateWorkflowSecret(ctx, workflowID, i.Generation+1, salt); err != nil {
		return "", err
	}
	return s.p.SecretOf(salt), nil
}

// workflowHookURL is where an outside system posts to a workflow; the
// token goes in the query or the header X-Aiyori-Token.
func (s *Service) workflowHookURL(workflowID uuid.UUID) string {
	return strings.TrimRight(s.p.PublicURL, "/") + "/api/v1/hooks/workflows/" + workflowID.String()
}

// SetWorkflowBearer seals token for the workflow's calls to rawURL, bound
// to that URL; "" removes it.
func (s *Service) SetWorkflowBearer(ctx context.Context, workflowID uuid.UUID, rawURL, token string) (BearerOutcome, error) {
	u, err := CheckURL("url", rawURL)
	if err != nil {
		return BearerKept, err
	}
	e, err := s.endpoint(ctx, workflowID, u)
	if err != nil {
		return BearerKept, err
	}
	out, err := s.ChangeBearer(ctx, &e, e.URL, &token)
	if err != nil || out == BearerKept {
		return out, err
	}
	return out, s.p.Store.UpdateIntegration(ctx, e)
}

// endpoint is the workflow's row for url, made at its first need. It is
// signed with the workflow's own row's secret (signer), so its salt is
// only the column's.
func (s *Service) endpoint(ctx context.Context, workflowID uuid.UUID, url string) (Integration, error) {
	e, err := s.p.Store.WorkflowEndpoint(ctx, workflowID, url)
	if !errors.Is(err, ErrNotFound) {
		return e, err
	}
	w, err := s.workflowRow(ctx, workflowID)
	if err != nil {
		return Integration{}, err
	}
	err = s.p.Store.InsertWorkflowRow(ctx, Integration{
		ID: uuid.NewV7(), Kind: KindEndpoint, Name: "endpoint", URL: url, WorkflowID: workflowID, CreatedBy: workflowID,
		CreatedAt: s.p.Now(), SecretSalt: w.SecretSalt, Generation: w.Generation,
	})
	if err != nil {
		return Integration{}, err
	}
	return s.p.Store.WorkflowEndpoint(ctx, workflowID, url)
}

// WorkflowEndpointsOf is what a workflow holds here.
func (s *Service) WorkflowEndpointsOf(ctx context.Context, workflowID uuid.UUID) (WorkflowEndpoints, error) {
	out := WorkflowEndpoints{BearerSet: map[string]bool{}}
	switch w, err := s.p.Store.WorkflowRow(ctx, workflowID); {
	case err == nil && w.TokenHash != nil:
		out.HookURL = s.workflowHookURL(workflowID)
	case err != nil && !errors.Is(err, ErrNotFound):
		return WorkflowEndpoints{}, err
	}
	ends, err := s.p.Store.WorkflowEndpoints(ctx, workflowID)
	for _, e := range ends {
		out.BearerSet[e.URL] = e.Bearer != nil
	}
	return out, err
}

// Signer is the row whose salt signs i's requests: a workflow's endpoint
// signs with its workflow's secret, every other integration with its own.
func (s *Service) Signer(ctx context.Context, i Integration) (Integration, error) {
	if i.Kind != KindEndpoint {
		return i, nil
	}
	return s.p.Store.WorkflowRow(ctx, i.WorkflowID)
}

// Call queues a workflow's call; the delivery worker signs, sends and
// retries it, and CallSettled tells when it ended. A host admins listed
// is reached only by a privileged call; demo mode sends nothing.
func (s *Service) Call(ctx context.Context, c Call) error {
	if err := s.RefuseInDemo("a call"); err != nil {
		return err
	}
	u, err := CheckURL("url", c.URL)
	if err != nil {
		return err
	}
	if err := s.CheckTarget(ctx, "url", u, c.Privileged); err != nil {
		return err
	}
	e, err := s.endpoint(ctx, c.WorkflowID, u)
	if err != nil {
		return err
	}
	if e.Privileged != c.Privileged {
		e.Privileged = c.Privileged
		if err := s.p.Store.UpdateIntegration(ctx, e); err != nil {
			return err
		}
	}
	body, err := c.Body(e.ID)
	if err != nil {
		return err
	}
	if len(body) > MaxCallBody {
		return Invalid("body", fmt.Sprintf("at most %d bytes", MaxCallBody))
	}
	sealedBody, err := s.p.Sealer.Seal(ctx, body, dataBinding("call", c.ID)...)
	if err != nil {
		return err
	}
	now := s.p.Now()
	queued, err := s.p.Store.InsertCall(ctx, Delivery{
		ID: c.ID, IntegrationID: e.ID, Status: egress.DeliveryPending, NextAttemptAt: &now,
		CreatedAt: now, UpdatedAt: now, Body: sealedBody,
	})
	if err == nil && queued {
		s.p.Waker()
	}
	return err
}

// CallOutcomeOf is how the call id ended, or that it has not yet.
func (s *Service) CallOutcomeOf(ctx context.Context, id uuid.UUID) (CallOutcome, error) {
	d, err := s.p.Store.DeliveryByID(ctx, id)
	if err != nil {
		return CallOutcome{}, err
	}
	out := CallOutcome{
		Settled: d.Status != egress.DeliveryPending, Delivered: d.Status == egress.DeliveryDelivered,
		StatusCode: d.StatusCode, Error: d.Plain().Error,
	}
	if d.Answer != nil {
		out.Answer, err = s.p.Sealer.Open(ctx, d.Answer, dataBinding("answer", d.ID)...)
	}
	return out, err
}

// VerifyWorkflowToken checks a workflow webhook's token, the only
// credential of a POST to it: a wrong token and a workflow without one
// both answer ErrBadToken.
func (s *Service) VerifyWorkflowToken(ctx context.Context, workflowID uuid.UUID, token string) error {
	i, err := s.p.Store.WorkflowRow(ctx, workflowID)
	if errors.Is(err, ErrNotFound) || err == nil && (i.TokenHash == nil || !egress.TokenMatches(token, i.TokenHash)) {
		return ErrBadToken
	}
	return err
}

// ReceiveWorkflow keeps the body of a POST VerifyWorkflowToken accepted
// and tells the workflows module (WebhookReceived), in one transaction;
// each workflow's webhook takes as many posts as the Limiter lets it.
func (s *Service) ReceiveWorkflow(ctx context.Context, workflowID uuid.UUID, body []byte) (uuid.UUID, error) {
	allowed, _, err := s.p.Limiter.Allow(ctx, "workflow-webhook:"+workflowID.String())
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("rate limit: %w", err)
	}
	if !allowed {
		return uuid.UUID{}, ErrRateLimited
	}
	r := Received{ID: uuid.NewV7(), WorkflowID: workflowID, CreatedAt: s.p.Now()}
	r.Body, err = s.p.Sealer.Seal(ctx, body, dataBinding("received", r.ID)...)
	if err != nil {
		return uuid.UUID{}, err
	}
	err = s.Emit(ctx, ReceivedEvent(r), func(ctx context.Context, tx Store) error { return tx.InsertReceived(ctx, r) })
	return r.ID, err
}

// ReceivedBody is a webhook trigger's body until the workflows module
// forgets it (ForgetReceived); ErrNotFound after.
func (s *Service) ReceivedBody(ctx context.Context, id uuid.UUID) (Received, error) {
	r, err := s.p.Store.Received(ctx, id)
	if err != nil {
		return Received{}, err
	}
	r.Body, err = s.p.Sealer.Open(ctx, r.Body, dataBinding("received", r.ID)...)
	return r, err
}

// ForgetReceived deletes a body once its runs hold what they need.
func (s *Service) ForgetReceived(ctx context.Context, id uuid.UUID) error {
	return s.p.Store.DeleteReceived(ctx, id)
}

// RemoveWorkflow deletes a deleted workflow's rows, its queued calls and
// the bodies it received: its token takes no post any more.
func (s *Service) RemoveWorkflow(ctx context.Context, workflowID uuid.UUID) error {
	return s.p.Store.DeleteWorkflowRows(ctx, workflowID)
}

// A call's body, its answer and a webhook's body hold a run's data, which
// may quote messages, so they are sealed at rest (SECRETS_KEK), each bound
// to its row: what one row holds never opens as another's.

func dataBinding(kind string, id uuid.UUID) []string {
	return []string{"workflow-" + kind, id.String()}
}

// OpenCallBody is what the call d sends.
func (s *Service) OpenCallBody(ctx context.Context, d Delivery) ([]byte, error) {
	return s.p.Sealer.Open(ctx, d.Body, dataBinding("call", d.ID)...)
}

// SealAnswer seals what the receiver of the call d answered.
func (s *Service) SealAnswer(ctx context.Context, d Delivery, answer []byte) ([]byte, error) {
	return s.p.Sealer.Seal(ctx, answer, dataBinding("answer", d.ID)...)
}
