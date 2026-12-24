// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectorstest

import (
	"context"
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
func (s *Connectors) SettleCall(_ context.Context, id uuid.UUID, state connectors.CallState, out connectors.CallOutcome, at time.Time) error {
	settled := s.change(id, func(c *connectors.Call) {
		c.State, c.CallOutcome, c.ChangedAt = state, out, at
		if state != connectors.CallAsks {
			c.Input = map[string]string{}
		}
	}, connectors.CallQueued, connectors.CallRunning)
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
	maps.DeleteFunc(s.calls, func(_ uuid.UUID, c connectors.Call) bool {
		ended := c.State == connectors.CallSucceeded || c.State == connectors.CallFailed
		return ended && c.ChangedAt.Before(settled) || c.CreatedAt.Before(made)
	})
	return nil
}

// emptyCalls takes a person's words out of the calls. The caller holds
// s.mu.
func (s *Connectors) emptyCalls(userID uuid.UUID) {
	for id, c := range s.calls {
		if c.PersonID != userID && !slices.Contains(c.People, userID) {
			continue
		}
		c.Input, c.Answer, c.Recipients = map[string]string{}, "", nil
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
	person, writer := uuid.NewV7(), uuid.NewV7()
	add := func() connectors.Call {
		c := connectors.Call{NewCall: connectors.NewCall{
			ID: uuid.NewV7(), ServerID: uuid.NewV7(), Tool: "create", Input: map[string]string{"title": "words"},
			PersonID: person, People: []uuid.UUID{writer}, Depth: 2, Filled: []string{"title"},
		}, State: connectors.CallQueued, CreatedAt: at, ChangedAt: at}
		if err := s.InsertCall(t.Context(), c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	want := func(id uuid.UUID, state connectors.CallState, input, answer string) connectors.Call {
		t.Helper()
		got, err := s.Call(t.Context(), id)
		if err != nil || got.State != state || got.Input["title"] != input || got.Answer != answer {
			t.Errorf("the call: %+v, %v; want %s with %q, %q", got, err, state, input, answer)
		}
		return got
	}
	c := add()
	c.Tool = "other"
	if err := s.InsertCall(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if got := want(c.ID, connectors.CallQueued, "words", ""); got.Tool != "create" || got.Depth != 2 || !slices.Equal(got.People, []uuid.UUID{writer}) || !slices.Equal(got.Filled, c.Filled) || !got.CreatedAt.Equal(at) {
		t.Errorf("stored %+v", got)
	}
	asks := connectors.CallOutcome{CallQuestion: connectors.CallQuestion{Guarded: true, Group: "mail", Recipients: []string{"a@example.com"}, Digest: "now"}}
	if err := s.SettleCall(t.Context(), c.ID, connectors.CallAsks, asks, at); err != nil {
		t.Fatal(err)
	}
	if got := want(c.ID, connectors.CallAsks, "words", ""); !got.Guarded || got.Group != "mail" || got.Digest != "now" || !slices.Equal(got.Recipients, asks.Recipients) {
		t.Errorf("a call that asks: %+v", got)
	}
	stale, err := s.AllowCall(t.Context(), c.ID, "before", true, at)
	if err != nil || stale {
		t.Errorf("a yes to what it asked before: %v, %v", stale, err)
	}
	want(c.ID, connectors.CallAsks, "words", "")
	allowed, err := s.AllowCall(t.Context(), c.ID, "now", true, at)
	again, errAgain := s.AllowCall(t.Context(), c.ID, "now", true, at)
	if err != nil || errAgain != nil || !allowed || again {
		t.Errorf("allowed %v, again %v; %v %v", allowed, again, err, errAgain)
	}
	if got := want(c.ID, connectors.CallQueued, "words", ""); !got.Allowed || !got.Guests || !got.Guarded {
		t.Errorf("an allowed call: %+v", got)
	}
	began, err := s.BeginCall(t.Context(), c.ID, at)
	again, errAgain = s.BeginCall(t.Context(), c.ID, at)
	if err != nil || errAgain != nil || !began || again {
		t.Errorf("began %v, again %v; %v %v", began, again, err, errAgain)
	}
	for _, answer := range []string{"made", "twice"} {
		if err := s.SettleCall(t.Context(), c.ID, connectors.CallSucceeded, connectors.CallOutcome{Answer: answer}, at); err != nil {
			t.Fatal(err)
		}
	}
	want(c.ID, connectors.CallSucceeded, "", "made")

	open := add()
	if err := s.ErasePerson(t.Context(), writer); err != nil {
		t.Fatal(err)
	}
	if got := want(open.ID, connectors.CallFailed, "", ""); len(got.People) != 0 {
		t.Errorf("an erased writer stays: %+v", got)
	}
	want(c.ID, connectors.CallSucceeded, "", "")

	if err := s.PurgeCalls(t.Context(), at, at.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	want(c.ID, connectors.CallSucceeded, "", "")
	if err := s.PurgeCalls(t.Context(), at.Add(time.Minute), at.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Call(t.Context(), c.ID); err == nil {
		t.Error("an answered call is kept")
	}
}
