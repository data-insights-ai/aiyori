// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"bytes"
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"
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
	// order are the calls' ids as they came.
	order    []uuid.UUID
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
		f.order = append(f.order, c.ID)
	}
	return nil
}

// Calls are the calls queued so far, in their order.
func (f *Integrations) Calls() []SentCall {
	defer f.lock()()
	out := make([]SentCall, 0, len(f.calls))
	for _, id := range f.order {
		out = append(out, f.calls[id])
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

// InsertCopy implements workflows.Store, as postgres does: a copy of an
// id there already or deleted adds nothing, a name taken refuses it.
func (s *Store) InsertCopy(_ context.Context, c workflows.Copy) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := c.Workflow
	if s.index(w.ID) >= 0 || s.tombstones[w.ID] {
		return false, nil
	}
	for _, o := range s.workflows {
		if holder(o) == holder(w) && o.Name == w.Name {
			return false, workflows.ErrNameTaken
		}
	}
	w.Version, w.UpdatedAt, w.CopyLimits = 1, w.CreatedAt, true
	s.workflows = append(s.workflows, clone(w))
	if s.copies == nil {
		s.copies = map[uuid.UUID]bool{}
	}
	s.copies[w.ID] = true
	if w.Enabled {
		if s.enabledAt == nil {
			s.enabledAt = map[uuid.UUID]time.Time{}
		}
		s.enabledAt[w.ID] = w.CreatedAt
	}
	if s.versions == nil {
		s.versions = map[uuid.UUID][]workflows.Version{}
	}
	s.versions[w.ID] = []workflows.Version{{Number: 1, Definition: bytes.Clone(w.Definition), CreatedBy: w.OwnerID, CreatedAt: w.CreatedAt}}
	by := cmp.Or(w.OwnerID, c.By)
	s.setEnabler(w.ID, 1, by)
	s.told(w, c, by)
	return true, nil
}

// told records who confirmed c's workflow w, its account's place and its
// event, as InsertCopy does in postgres. The caller holds s.mu.
func (s *Store) told(w workflows.Workflow, c workflows.Copy, by uuid.UUID) {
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
}

// InCopy implements workflows.Store: the fake has no transaction, and a
// test that needs one interrupted fails a step after the writes it wants.
func (s *Store) InCopy(ctx context.Context, _ uuid.UUID, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

// CopyOf implements workflows.Store.
func (s *Store) CopyOf(_ context.Context, id uuid.UUID) (workflows.CopyState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := workflows.CopyState{Deleted: s.tombstones[id]}
	if i := s.index(id); i >= 0 {
		st.Workflow, st.Found = clone(s.workflows[i]), true
	}
	return st, nil
}

// bury keeps a deleted copy's id until its source goes (EndCopy), as
// postgres does. The caller holds s.mu.
func (s *Store) bury(id uuid.UUID) {
	if !s.copies[id] {
		return
	}
	if s.tombstones == nil {
		s.tombstones = map[uuid.UUID]bool{}
	}
	s.tombstones[id] = true
}

// EndCopy implements workflows.Store.
func (s *Store) EndCopy(_ context.Context, id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tombstones, id)
	return nil
}

// CopyIDs implements workflows.Store.
func (s *Store) CopyIDs(_ context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []uuid.UUID
	for id := range s.copies {
		if (s.index(id) >= 0 || s.tombstones[id]) && after.Compare(id) < 0 {
			out = append(out, id)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out[:min(limit, len(out))], nil
}

// DropHeldCopy implements workflows.Store.
func (s *Store) DropHeldCopy(_ context.Context, id uuid.UUID, ev workflows.Event) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	// One that ran may have held runs, as in postgres.
	if _, ran := s.enabledAt[id]; i < 0 || ran || !workflows.Held(s.workflows[i]) {
		return false, nil
	}
	if account := s.workflows[i].AccountID; account != (uuid.UUID{}) {
		s.retired = append(s.retired, Retirement{AccountID: account, WorkflowID: id})
	}
	s.remove(i, records.HeldScope{})
	s.events = append(s.events, ev)
	return true, nil
}
