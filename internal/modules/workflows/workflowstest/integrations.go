// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"bytes"
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Integrations is an in-memory fake of what the integrations module
// keeps for workflows: tokens, secrets, bearer tokens, received bodies
// and calls, which a test settles (Settle). Internal hosts are those
// named "*.internal".
type Integrations struct {
	mu       sync.Mutex
	tokens   map[uuid.UUID]string
	bearers  map[uuid.UUID]map[string]bool
	received map[uuid.UUID]integrations.Received
	calls    map[uuid.UUID]SentCall
	outcomes map[uuid.UUID]integrations.CallOutcome
	removed  []uuid.UUID
	// Answer is what a call sent at once answers (CallNow).
	Answer integrations.CallOutcome
}

// SentCall is a call as the fake queued it.
type SentCall struct {
	integrations.Call
	Body []byte
}

func (f *Integrations) lock() func() {
	f.mu.Lock()
	if f.tokens == nil {
		f.tokens, f.bearers = map[uuid.UUID]string{}, map[uuid.UUID]map[string]bool{}
		f.received, f.calls = map[uuid.UUID]integrations.Received{}, map[uuid.UUID]SentCall{}
		f.outcomes = map[uuid.UUID]integrations.CallOutcome{}
	}
	return f.mu.Unlock
}

// CheckTarget refuses a host named *.internal unless privileged, and
// http elsewhere.
func (f *Integrations) CheckTarget(_ context.Context, field, raw string, privileged bool) error {
	listed := strings.Contains(raw, ".internal")
	switch {
	case listed && !privileged:
		return &integrations.TargetRefused{Field: field, Rule: "listed", Listed: true}
	case !listed && !strings.HasPrefix(raw, "https://"):
		return &integrations.TargetRefused{Field: field, Rule: "https"}
	}
	return nil
}

// IssueWorkflowToken implements workflows.Integrations.
func (f *Integrations) IssueWorkflowToken(_ context.Context, workflowID uuid.UUID) (integrations.WorkflowHook, error) {
	defer f.lock()()
	token := uuid.NewV4().String()
	f.tokens[workflowID] = token
	return integrations.WorkflowHook{URL: "https://aiyori.test/api/v1/hooks/workflows/" + workflowID.String() + "?token=" + token, Token: token}, nil
}

// RotateWorkflowSecret implements workflows.Integrations.
func (f *Integrations) RotateWorkflowSecret(context.Context, uuid.UUID) (string, error) {
	return "whsec_" + uuid.NewV4().String(), nil
}

// SetWorkflowBearer implements workflows.Integrations.
func (f *Integrations) SetWorkflowBearer(_ context.Context, workflowID uuid.UUID, url, token string) (integrations.BearerOutcome, error) {
	defer f.lock()()
	if f.bearers[workflowID] == nil {
		f.bearers[workflowID] = map[string]bool{}
	}
	if token == "" {
		delete(f.bearers[workflowID], url)
		return integrations.BearerRemoved, nil
	}
	f.bearers[workflowID][url] = true
	return integrations.BearerSet, nil
}

// WorkflowEndpointsOf implements workflows.Integrations.
func (f *Integrations) WorkflowEndpointsOf(_ context.Context, workflowID uuid.UUID) (integrations.WorkflowEndpoints, error) {
	defer f.lock()()
	out := integrations.WorkflowEndpoints{BearerSet: map[string]bool{}}
	if f.tokens[workflowID] != "" {
		out.HookURL = "https://aiyori.test/api/v1/hooks/workflows/" + workflowID.String()
	}
	for url := range f.bearers[workflowID] {
		out.BearerSet[url] = true
	}
	return out, nil
}

// RemoveWorkflow implements workflows.Integrations.
func (f *Integrations) RemoveWorkflow(_ context.Context, workflowID uuid.UUID) error {
	defer f.lock()()
	delete(f.tokens, workflowID)
	f.removed = append(f.removed, workflowID)
	return nil
}

// Receive keeps a body for the workflow, as a POST to its webhook does,
// and returns its id for WebhookReceived.
func (f *Integrations) Receive(workflowID uuid.UUID, body string) uuid.UUID {
	defer f.lock()()
	id := uuid.NewV7()
	f.received[id] = integrations.Received{ID: id, WorkflowID: workflowID, Body: []byte(body)}
	return id
}

// ReceivedBody implements runs.Calls.
func (f *Integrations) ReceivedBody(_ context.Context, id uuid.UUID) (integrations.Received, error) {
	defer f.lock()()
	r, ok := f.received[id]
	if !ok {
		return integrations.Received{}, integrations.ErrNotFound
	}
	return r, nil
}

// ForgetReceived implements runs.Calls.
func (f *Integrations) ForgetReceived(_ context.Context, id uuid.UUID) error {
	defer f.lock()()
	delete(f.received, id)
	return nil
}

// Call implements runs.Calls: queued once per id, its body built at once.
func (f *Integrations) Call(ctx context.Context, c integrations.Call) error {
	if err := f.CheckTarget(ctx, "url", c.URL, c.Privileged); err != nil {
		return err
	}
	body, err := c.Body(c.WorkflowID)
	if err != nil {
		return err
	}
	defer f.lock()()
	if _, ok := f.calls[c.ID]; !ok {
		f.calls[c.ID] = SentCall{Call: c, Body: body}
	}
	return nil
}

// Calls are the calls queued so far.
func (f *Integrations) Calls() []SentCall {
	defer f.lock()()
	out := make([]SentCall, 0, len(f.calls))
	for _, c := range f.calls {
		out = append(out, c)
	}
	return out
}

// Settle ends the call id with out, as the delivery worker does.
func (f *Integrations) Settle(id uuid.UUID, out integrations.CallOutcome) {
	defer f.lock()()
	out.Settled = true
	f.outcomes[id] = out
}

// CallOutcomeOf implements runs.Calls.
func (f *Integrations) CallOutcomeOf(_ context.Context, id uuid.UUID) (integrations.CallOutcome, error) {
	defer f.lock()()
	if _, ok := f.calls[id]; !ok {
		return integrations.CallOutcome{}, integrations.ErrNotFound
	}
	return f.outcomes[id], nil
}

// Removed are the workflows whose rows were removed.
func (f *Integrations) Removed() []uuid.UUID {
	defer f.lock()()
	return append([]uuid.UUID(nil), f.removed...)
}

// InsertCopy implements workflows.Store, as postgres does: a copy of an
// id there already adds nothing, a name taken refuses it.
func (s *Store) InsertCopy(_ context.Context, c workflows.Copy) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := c.Workflow
	if s.index(w.ID) >= 0 {
		return false, nil
	}
	for _, o := range s.workflows {
		if holder(o) == holder(w) && o.Name == w.Name {
			return false, workflows.ErrNameTaken
		}
	}
	w.Version, w.UpdatedAt, w.CopyLimits = 1, w.CreatedAt, true
	s.workflows = append(s.workflows, clone(w))
	if s.versions == nil {
		s.versions = map[uuid.UUID][]workflows.Version{}
	}
	s.versions[w.ID] = []workflows.Version{{Number: 1, Definition: bytes.Clone(w.Definition), CreatedBy: w.OwnerID, CreatedAt: w.CreatedAt}}
	by := cmp.Or(w.OwnerID, c.By)
	s.setEnabler(w.ID, 1, by)
	confirmer := by
	if w.Workspace() {
		confirmer = workflows.ByUpgrade
	}
	if c.Confirmed && confirmer != (uuid.UUID{}) {
		s.confirmations = append(s.confirmations, confirmation{workflowID: w.ID, version: 1, by: confirmer})
	}
	if c.Place != (uuid.UUID{}) && w.AccountID != (uuid.UUID{}) {
		if s.places == nil {
			s.places = map[uuid.UUID][]uuid.UUID{}
		}
		s.places[w.AccountID] = append(s.places[w.AccountID], c.Place)
	}
	if w.Personal() {
		s.events = append(s.events, workflows.Event{
			WorkflowID: w.ID, PersonID: w.OwnerID, Notices: c.Notices, Review: w.PausedReason == workflows.ErrorReview,
		})
	} else {
		s.events = append(s.events, workflows.Event{WorkflowID: w.ID, ChannelID: w.ChannelID, Notices: c.Notices, Commands: w.Command() != ""})
	}
	return true, nil
}

// SettleCopy implements workflows.Store.
func (s *Store) SettleCopy(_ context.Context, id uuid.UUID, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// One without an owner never runs, but a workspace workflow, which has none.
	if i := s.index(id); i >= 0 && s.workflows[i].PausedReason == workflows.ErrorCopying &&
		(reason != "" || s.workflows[i].OwnerID != uuid.UUID{} || s.workflows[i].Workspace()) {
		s.workflows[i].Enabled, s.workflows[i].PausedReason = reason == "", reason
	}
	return nil
}

// CallNow implements runs.Calls: sent at once, it answers Answer, and is
// kept as a call it sent.
func (f *Integrations) CallNow(ctx context.Context, c integrations.Call) (integrations.CallOutcome, error) {
	if err := f.Call(ctx, c); err != nil {
		return integrations.CallOutcome{}, err
	}
	defer f.lock()()
	out := f.Answer
	out.Settled = true
	return out, nil
}

// KeepCopyLimits makes the workflow id one the upgrade copied, which keeps
// its source's limits (Workflow.CopyLimits), as a test sets it.
func (s *Store) KeepCopyLimits(id uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.index(id); i >= 0 {
		s.workflows[i].CopyLimits = true
	}
}

// RefreshCopy implements workflows.Store.
func (s *Store) RefreshCopy(_ context.Context, c workflows.Copy) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(c.Workflow.ID)
	if i < 0 || !heldCopy(s.workflows[i]) {
		return nil // running, gone, or touched by a person, as in postgres
	}
	w := &s.workflows[i]
	ev := workflows.Event{WorkflowID: w.ID, ChannelID: w.ChannelID, Commands: w.Command() != "", Notices: c.Notices}
	if w.Personal() {
		ev.ChannelID, ev.PersonID = uuid.UUID{}, w.OwnerID
		ev.Review = c.Workflow.PausedReason == workflows.ErrorReview || w.PausedReason == workflows.ErrorReview
	}
	if w.PausedReason == workflows.ErrorReview {
		ev.Notices = nil // told once, when first held for review
	}
	s.events = append(s.events, ev)
	w.PausedReason = c.Workflow.PausedReason
	sameOwner := w.OwnerID == c.Workflow.OwnerID
	if !w.Personal() && c.Workflow.OwnerID != (uuid.UUID{}) {
		w.OwnerID = c.Workflow.OwnerID
	}
	w.AccountID = cmp.Or(c.Workflow.AccountID, w.AccountID)
	if bytes.Equal(w.Definition, c.Workflow.Definition) && sameOwner {
		return nil
	}
	w.Version++
	w.Definition = bytes.Clone(c.Workflow.Definition)
	s.versions[w.ID] = append(s.versions[w.ID], workflows.Version{
		Number: w.Version, Definition: bytes.Clone(w.Definition), CreatedBy: w.OwnerID, CreatedAt: c.Workflow.CreatedAt,
	})
	by := cmp.Or(w.OwnerID, c.By)
	s.setEnabler(w.ID, w.Version, by)
	confirmer := by
	if w.Workspace() {
		confirmer = workflows.ByUpgrade
	}
	if c.Confirmed && confirmer != (uuid.UUID{}) {
		s.confirmations = append(s.confirmations, confirmation{workflowID: w.ID, version: w.Version, by: confirmer})
	}
	return nil
}

// heldCopy reports whether only the copy wrote w: not running, paused as
// the copy left it, and with no version a person wrote.
func heldCopy(w workflows.Workflow) bool {
	return !w.Enabled && w.CopyLimits &&
		slices.Contains([]string{workflows.ErrorCopying, workflows.ErrorOwnerLost, workflows.ErrorReview}, w.PausedReason)
}

// DropHeldCopy implements workflows.Store.
func (s *Store) DropHeldCopy(_ context.Context, id uuid.UUID, ev workflows.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 || !heldCopy(s.workflows[i]) || s.sourceMarked[id] && s.workflows[i].Personal() {
		return nil
	}
	if account := s.workflows[i].AccountID; account != (uuid.UUID{}) {
		s.retired = append(s.retired, Retirement{AccountID: account, WorkflowID: id})
	}
	s.remove(i, records.HeldScope{})
	s.events = append(s.events, ev)
	return nil
}

// HeldCopies implements workflows.Store.
func (s *Store) HeldCopies(_ context.Context, after uuid.UUID, limit int) ([]workflows.HeldCopy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.HeldCopy
	for _, w := range s.workflows {
		if heldCopy(w) && after.Compare(w.ID) < 0 {
			out = append(out, workflows.HeldCopy{ID: w.ID, SourceMarked: s.sourceMarked[w.ID]})
		}
	}
	slices.SortFunc(out, func(a, b workflows.HeldCopy) int { return a.ID.Compare(b.ID) })
	return out[:min(limit, len(out))], nil
}

// MarkCopySource implements workflows.Store.
func (s *Store) MarkCopySource(_ context.Context, id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sourceMarked == nil {
		s.sourceMarked = map[uuid.UUID]bool{}
	}
	s.sourceMarked[id] = true
	return nil
}
