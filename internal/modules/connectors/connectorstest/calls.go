// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectorstest

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// InsertCall implements connectors.CallStore.
func (s *Connectors) InsertCall(_ context.Context, c connectors.Call) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.calls[c.ID]; !ok {
		c.Input = maps.Clone(c.Input)
		s.calls[c.ID] = c
	}
	return nil
}

// Call implements connectors.CallStore.
func (s *Connectors) Call(_ context.Context, id uuid.UUID) (connectors.Call, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.calls[id]
	if !ok {
		return connectors.Call{}, connectors.ErrNotFound
	}
	return c, nil
}

// change changes a call in one of the states from, and reports whether it
// did.
func (s *Connectors) change(id uuid.UUID, fn func(*connectors.Call), from ...connectors.CallState) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.calls[id]
	if !ok || !slices.Contains(from, c.State) {
		return false
	}
	fn(&c)
	s.calls[id] = c
	return true
}

// AllowCall implements connectors.CallStore.
func (s *Connectors) AllowCall(_ context.Context, id uuid.UUID, digest string, guests bool, at time.Time) (bool, error) {
	if c, err := s.Call(context.Background(), id); err != nil || c.Digest != digest {
		return false, nil //nolint:nilerr // a call that is gone is not allowed
	}
	return s.change(id, func(c *connectors.Call) {
		c.State, c.Allowed, c.Guests, c.ChangedAt = connectors.CallQueued, true, guests, at
	}, connectors.CallAsks), nil
}

// BeginCall implements connectors.CallStore.
func (s *Connectors) BeginCall(_ context.Context, id uuid.UUID, at time.Time) (bool, error) {
	return s.change(id, func(c *connectors.Call) { c.State, c.ChangedAt = connectors.CallRunning, at }, connectors.CallQueued), nil
}

// SettleCall implements connectors.CallStore.
func (s *Connectors) SettleCall(
	_ context.Context, id uuid.UUID, from, state connectors.CallState, out connectors.CallOutcome, at time.Time,
) error {
	settled := s.change(id, func(c *connectors.Call) {
		if c.Ended {
			out = connectors.CallOutcome{}
		}
		c.State, c.CallOutcome, c.ChangedAt = state, out, at
		if state != connectors.CallAsks {
			c.Input = map[string]string{}
		}
	}, from)
	if settled {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.settled = append(s.settled, id)
	}
	return nil
}

// PurgeCalls implements connectors.CallStore.
func (s *Connectors) PurgeCalls(_ context.Context, settled, made time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, c := range s.calls {
		if (c.State == connectors.CallSucceeded || c.State == connectors.CallFailed) && c.ChangedAt.Before(settled) && !c.Ended {
			s.end(id, c, c.ChangedAt)
		}
	}
	maps.DeleteFunc(s.calls, func(_ uuid.UUID, c connectors.Call) bool { return c.CreatedAt.Before(made) })
	return nil
}

// end ends a call; the caller holds s.mu.
func (s *Connectors) end(id uuid.UUID, c connectors.Call, at time.Time) {
	if c.State == connectors.CallQueued || c.State == connectors.CallAsks {
		c.State = connectors.CallFailed
	}
	c.Input, c.Answer, c.Account, c.Recipients, c.People, c.ChangedAt, c.Ended = map[string]string{}, "", "", nil, nil, at, true
	s.calls[id] = c
}

// EndCall implements connectors.CallStore.
func (s *Connectors) EndCall(_ context.Context, id uuid.UUID, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.calls[id]; ok && !c.Ended {
		s.end(id, c, at)
	}
	return nil
}

// EndCalls implements connectors.CallStore.
func (s *Connectors) EndCalls(_ context.Context, workflowID uuid.UUID, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, c := range s.calls {
		if c.WorkflowID == workflowID && !c.Ended {
			s.end(id, c, at)
		}
	}
	return nil
}

// emptyCalls takes a person's words out of the calls. The caller holds
// s.mu.
func (s *Connectors) emptyCalls(userID uuid.UUID) {
	for id, c := range s.calls {
		if c.PersonID != userID && !slices.Contains(c.People, userID) {
			continue
		}
		c.Input, c.Answer, c.Account, c.Recipients = map[string]string{}, "", "", nil
		c.People = slices.DeleteFunc(slices.Clone(c.People), func(p uuid.UUID) bool { return p == userID })
		if c.PersonID == userID {
			c.PersonID = uuid.UUID{}
		}
		if c.State != connectors.CallSucceeded && c.State != connectors.CallFailed {
			c.State = connectors.CallFailed
			s.settled = append(s.settled, id)
		}
		s.calls[id] = c
	}
}

// Settled are the calls told with connectors.CallSettled so far.
func (s *Connectors) Settled() []uuid.UUID {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.settled)
}

// calls checks a call's life in a store: it goes out once, asks
// and goes on when allowed, keeps its input only while it needs it, and
// is emptied with whoever wrote it.
func calls(t *testing.T, s connectors.Store) {
	person, writer, workflow := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	add := func() connectors.Call {
		c := connectors.Call{
			ID: uuid.NewV7(), WorkflowID: workflow, ServerID: uuid.NewV7(), Tool: "create", Input: map[string]string{"title": "words"},
			PersonID: person, People: []uuid.UUID{writer}, Depth: 2, Filled: []string{"title"},
			State: connectors.CallQueued, CreatedAt: at, ChangedAt: at,
		}
		if err := s.InsertCall(t.Context(), c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	want := func(id uuid.UUID, state connectors.CallState, input, answer string) connectors.Call {
		t.Helper()
		return wantStored(t, s, id, state, input, answer)
	}
	c := add()
	c.Tool = "other"
	if err := s.InsertCall(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	got := want(c.ID, connectors.CallQueued, "words", "")
	if got.Tool != "create" || got.Depth != 2 || !slices.Equal(got.People, c.People) || !slices.Equal(got.Filled, c.Filled) || !got.CreatedAt.Equal(at) {
		t.Errorf("stored %+v", got)
	}
	asks := connectors.CallOutcome{Guarded: true, Group: "mail", Recipients: []string{"a@example.com"}, Digest: "now", Account: "work"}
	if err := s.SettleCall(t.Context(), c.ID, connectors.CallQueued, connectors.CallAsks, asks, at); err != nil {
		t.Fatal(err)
	}
	got = want(c.ID, connectors.CallAsks, "words", "")
	if !got.Guarded || got.Group != "mail" || got.Digest != "now" || got.Account != "work" || !slices.Equal(got.Recipients, asks.Recipients) {
		t.Errorf("a call that asks: %+v", got)
	}
	allowedOnce(t, s, c.ID)
	goesOutOnce(t, s, c.ID)
	ended(t, s, add, workflow)
	emptied(t, s, c.ID, add().ID, writer)
}

// allowedOnce checks the call id, which asks "now": a yes to anything else
// changes nothing, and the yes to it counts once.
func allowedOnce(t *testing.T, s connectors.Store, id uuid.UUID) {
	t.Helper()
	stale, err := s.AllowCall(t.Context(), id, "before", true, at)
	if err != nil || stale {
		t.Errorf("a yes to what it asked before: %v, %v", stale, err)
	}
	wantStored(t, s, id, connectors.CallAsks, "words", "")
	allowed, err := s.AllowCall(t.Context(), id, "now", true, at)
	again, errAgain := s.AllowCall(t.Context(), id, "now", true, at)
	if err != nil || errAgain != nil || !allowed || again {
		t.Errorf("allowed %v, again %v; %v %v", allowed, again, err, errAgain)
	}
	if got := wantStored(t, s, id, connectors.CallQueued, "words", ""); !got.Allowed || !got.Guests || !got.Guarded {
		t.Errorf("an allowed call: %+v", got)
	}
}

// goesOutOnce checks that the queued call id goes out and is answered once.
func goesOutOnce(t *testing.T, s connectors.Store, id uuid.UUID) {
	t.Helper()
	began, err := s.BeginCall(t.Context(), id, at)
	again, errAgain := s.BeginCall(t.Context(), id, at)
	if err != nil || errAgain != nil || !began || again {
		t.Errorf("began %v, again %v; %v %v", began, again, err, errAgain)
	}
	// Another job that judged the call while it was queued finds it out.
	for _, state := range []connectors.CallState{connectors.CallAsks, connectors.CallFailed} {
		if err := s.SettleCall(t.Context(), id, connectors.CallQueued, state, connectors.CallOutcome{Digest: "late"}, at); err != nil {
			t.Fatal(err)
		}
		wantStored(t, s, id, connectors.CallRunning, "words", "")
	}
	for _, answer := range []string{"made", "twice"} {
		if err := s.SettleCall(t.Context(), id, connectors.CallRunning, connectors.CallSucceeded, connectors.CallOutcome{Answer: answer}, at); err != nil {
			t.Fatal(err)
		}
	}
	wantStored(t, s, id, connectors.CallSucceeded, "", "made")
}

// wantStored is the call as s has it, in state with input and answer.
func wantStored(t *testing.T, s connectors.Store, id uuid.UUID, state connectors.CallState, input, answer string) connectors.Call {
	t.Helper()
	got, err := s.Call(t.Context(), id)
	if err != nil || got.State != state || got.Input["title"] != input || got.Answer != answer {
		t.Errorf("the call: %+v, %v; want %s with %q, %q", got, err, state, input, answer)
	}
	return got
}

// emptied checks how the answered call done and the open one lose what
// writer wrote, and that an answered call goes after its time.
func emptied(t *testing.T, s connectors.Store, done, open, writer uuid.UUID) {
	t.Helper()
	if err := s.ErasePerson(t.Context(), writer); err != nil {
		t.Fatal(err)
	}
	if got := wantStored(t, s, open, connectors.CallFailed, "", ""); len(got.People) != 0 {
		t.Errorf("an erased writer stays: %+v", got)
	}
	wantStored(t, s, done, connectors.CallSucceeded, "", "")

	if err := s.PurgeCalls(t.Context(), at, at.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	wantStored(t, s, done, connectors.CallSucceeded, "", "")
	if err := s.PurgeCalls(t.Context(), at.Add(time.Minute), at.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	wantStored(t, s, done, connectors.CallSucceeded, "", "")
	if err := s.PurgeCalls(t.Context(), at.Add(-time.Hour), at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Call(t.Context(), done); err == nil {
		t.Error("a call no run can make again is kept")
	}
}

// ended checks that a call nobody waits for any more never goes out, and
// that one that is out already keeps no word of its answer.
func ended(t *testing.T, s connectors.Store, add func() connectors.Call, workflow uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	asks := connectors.CallOutcome{Digest: "now", Account: "work", Recipients: []string{"a@example.com"}}
	queued, asking, running, late, other := add(), add(), add(), add(), add()
	steps := []func() error{
		func() error {
			return s.SettleCall(ctx, asking.ID, connectors.CallQueued, connectors.CallAsks, asks, at)
		},
		func() error { return began(ctx, s, running.ID) },
		func() error { return began(ctx, s, late.ID) },
		func() error { return s.EndCall(ctx, queued.ID, at) },
		func() error { return s.EndCall(ctx, asking.ID, at) },
		func() error { return s.EndCall(ctx, running.ID, at) },
		func() error { return s.EndCall(ctx, late.ID, at) },
		func() error {
			return s.SettleCall(ctx, running.ID, connectors.CallRunning, connectors.CallSucceeded, connectors.CallOutcome{Answer: "words"}, at)
		},
		func() error {
			return s.SettleCall(ctx, late.ID, connectors.CallRunning, connectors.CallFailed, asks, at)
		},
	}
	for i, step := range steps {
		if err := step(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	wantStored(t, s, running.ID, connectors.CallSucceeded, "", "")
	for _, c := range []connectors.Call{queued, asking, late} {
		got := wantStored(t, s, c.ID, connectors.CallFailed, "", "")
		if !got.Ended || got.Account != "" || len(got.Recipients) != 0 || len(got.People) != 0 {
			t.Errorf("an ended call keeps %+v", got)
		}
	}
	if err := began(ctx, s, queued.ID); err == nil {
		t.Error("an ended call goes out")
	}
	wantStored(t, s, other.ID, connectors.CallQueued, "words", "")
	if err := s.EndCalls(ctx, workflow, at); err != nil {
		t.Fatal(err)
	}
	wantStored(t, s, other.ID, connectors.CallFailed, "", "")
}

var errNotBegun = errors.New("the call did not begin")

func began(ctx context.Context, s connectors.Store, id uuid.UUID) error {
	ok, err := s.BeginCall(ctx, id, at)
	if err == nil && !ok {
		return errNotBegun
	}
	return err
}
