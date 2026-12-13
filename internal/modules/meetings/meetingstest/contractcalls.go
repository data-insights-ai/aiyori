// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetingstest

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/runtime/v2/batchworker"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

func newCall(user uuid.UUID, space string) meetings.FollowedCall {
	return meetings.FollowedCall{
		ID: uuid.NewV7(), UserID: user, Tool: meetings.ToolGoogle, Account: "ada@example.org", ChannelID: uuid.NewV7(), KeyID: uuid.NewV7(),
		Space: space, Title: "Weekly", DueAt: at, FollowUntil: at.Add(24 * time.Hour), CreatedAt: at,
	}
}

func insertCall(t *testing.T, s meetings.Store, cs ...meetings.FollowedCall) {
	t.Helper()
	for _, c := range cs {
		if fresh, err := s.InsertCall(t.Context(), c); err != nil || !fresh {
			t.Fatalf("insert %s: %v, %v", c.Space, fresh, err)
		}
	}
}

func callID(c meetings.FollowedCall) uuid.UUID { return c.ID }

func calls(t *testing.T, open Opener) {
	s := open(t)
	ctx := t.Context()
	ada := uuid.NewV7()
	c := newCall(ada, "spaces/abc")
	insertCall(t, s, c)
	twice := newCall(uuid.NewV7(), "spaces/abc")
	if fresh, err := s.InsertCall(ctx, twice); err != nil || fresh {
		t.Errorf("a space followed twice: %v, %v", fresh, err)
	}
	got, err := s.CallBySpace(ctx, meetings.ToolGoogle, "spaces/abc")
	if err != nil || got.ID != c.ID || got.UserID != ada || got.Account != c.Account || got.ChannelID != c.ChannelID || got.KeyID != c.KeyID ||
		got.Title != c.Title || got.Subscription != "" || got.ExpiresAt != nil || !got.DueAt.Equal(at) ||
		!got.FollowUntil.Equal(c.FollowUntil) || !got.CreatedAt.Equal(at) {
		t.Errorf("by space: %+v, %v", got, err)
	}
	if _, err := s.CallBySpace(ctx, meetings.ToolZoom, "spaces/abc"); !errors.Is(err, meetings.ErrNotFound) {
		t.Errorf("at another tool: %v", err)
	}
	if _, err := s.CallByID(ctx, uuid.NewV7()); !errors.Is(err, meetings.ErrNotFound) {
		t.Errorf("an unknown call: %v", err)
	}
	if _, err := s.CallBySubscription(ctx, meetings.ToolGoogle, "subscriptions/none"); !errors.Is(err, meetings.ErrNotFound) {
		t.Errorf("an unknown subscription: %v", err)
	}
	callsDue(t, s, c)
	callsDeleted(t, s, ada)
}

// callsDue: a subscription and a delay set when a call is due; one
// followed no longer is not.
func callsDue(t *testing.T, s meetings.Store, c meetings.FollowedCall) {
	ctx := t.Context()
	sub := meetings.Subscription{Name: "subscriptions/meet-abc", Expires: at.Add(7 * time.Hour)}
	if err := s.SetCallSubscription(ctx, c.ID, sub, at.Add(6*time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, err := s.CallBySubscription(ctx, meetings.ToolGoogle, sub.Name)
	if err != nil || got.ID != c.ID || !sameTime(got.ExpiresAt, &sub.Expires) || !got.DueAt.Equal(at.Add(6*time.Hour)) {
		t.Errorf("by subscription: %+v, %v", got, err)
	}
	earlier, ended := newCall(c.UserID, "spaces/def"), newCall(c.UserID, "spaces/ghi")
	earlier.DueAt, ended.FollowUntil = at.Add(-time.Minute), at
	insertCall(t, s, earlier, ended)
	if due, err := s.CallsDue(ctx, at.Add(time.Hour), 10); err != nil || !slices.Equal(ids(due, callID), []uuid.UUID{earlier.ID}) {
		t.Errorf("due: %+v, %v", due, err)
	}
	if err := s.DelayCall(ctx, c.ID, at); err != nil {
		t.Fatal(err)
	}
	if err := s.DelayCall(ctx, uuid.NewV7(), at); err != nil {
		t.Errorf("delaying none: %v", err)
	}
	if due, _ := s.CallsDue(ctx, at, 10); !slices.Equal(ids(due, callID), []uuid.UUID{earlier.ID, c.ID}) {
		t.Errorf("due after the delay, the oldest due first: %+v", due)
	}
	if due, _ := s.CallsDue(ctx, at, 1); len(due) != 1 || due[0].ID != earlier.ID {
		t.Errorf("up to the limit: %+v", due)
	}
	if got, _ := s.CallByID(ctx, c.ID); got.Subscription != sub.Name {
		t.Errorf("the delay kept the subscription: %+v", got)
	}
	if n, err := s.DeleteCallsBefore(ctx, at); err != nil || n != 1 {
		t.Errorf("ended: %d, %v", n, err)
	}
	if _, err := s.CallByID(ctx, ended.ID); !errors.Is(err, meetings.ErrNotFound) {
		t.Errorf("the ended call: %v", err)
	}
}

// callsDeleted: one alone, a person's, a tool's.
func callsDeleted(t *testing.T, s meetings.Store, ada uuid.UUID) {
	ctx := t.Context()
	bob := uuid.NewV7()
	bobs := newCall(bob, "spaces/bob")
	insertCall(t, s, bobs)
	list, err := s.CallsOf(ctx, ada)
	if err != nil || len(list) != 2 || !slices.IsSortedFunc(list, func(a, b meetings.FollowedCall) int { return a.ID.Compare(b.ID) }) {
		t.Fatalf("ada's by id: %+v, %v", list, err)
	}
	if err := s.DeleteCall(ctx, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCall(ctx, list[0].ID); err != nil {
		t.Errorf("deleted twice: %v", err)
	}
	if left, _ := s.CallsOf(ctx, ada); len(left) != 1 || left[0].ID != list[1].ID {
		t.Errorf("ada's after one: %+v", left)
	}
	if err := s.DeleteCallsOf(ctx, ada); err != nil {
		t.Fatal(err)
	}
	if left, _ := s.CallsOf(ctx, ada); len(left) != 0 {
		t.Errorf("ada's after hers: %+v", left)
	}
	if err := s.DeleteCallsAt(ctx, meetings.ToolZoom); err != nil {
		t.Fatal(err)
	}
	if left, _ := s.CallsOf(ctx, bob); len(left) != 1 {
		t.Errorf("bob's after zoom's: %+v", left)
	}
	if err := s.DeleteCallsAt(ctx, meetings.ToolGoogle); err != nil {
		t.Fatal(err)
	}
	if left, _ := s.CallsOf(ctx, bob); len(left) != 0 {
		t.Errorf("bob's after google's: %+v", left)
	}
}

func newCallImport(call uuid.UUID, transcript string, due time.Time) meetings.CallImport {
	return meetings.CallImport{
		ID: uuid.NewV7(), CallID: call, Transcript: transcript, Status: meetings.ImportFailed, Attempts: 3, Error: "old", MessageID: uuid.NewV7(),
		NextAttemptAt: &due, CreatedAt: due.Add(time.Hour), UpdatedAt: due.Add(time.Hour),
	}
}

func callImports(t *testing.T, open Opener) {
	s := open(t)
	ctx := t.Context()
	c := newCall(uuid.NewV7(), "spaces/abc")
	insertCall(t, s, c)
	sooner, later := newCallImport(c.ID, "conferenceRecords/r/transcripts/t1", at), newCallImport(c.ID, "conferenceRecords/r/transcripts/t2", at.Add(time.Minute))
	for _, i := range []meetings.CallImport{later, sooner} {
		if fresh, err := s.InsertCallImport(ctx, i); err != nil || !fresh {
			t.Fatalf("insert: %v, %v", fresh, err)
		}
	}
	if fresh, err := s.InsertCallImport(ctx, newCallImport(c.ID, sooner.Transcript, at)); err != nil || fresh {
		t.Errorf("a transcript announced twice: %v, %v", fresh, err)
	}
	if _, err := s.InsertCallImport(ctx, newCallImport(uuid.NewV7(), sooner.Transcript, at)); !errors.Is(err, meetings.ErrNotFound) {
		t.Errorf("of a call that is gone: %v", err)
	}
	if _, ok, err := s.ClaimDueCallImport(ctx, at.Add(-time.Second), at.Add(time.Hour), uuid.NewV7()); err != nil || ok {
		t.Errorf("claimed before it was due: %v, %v", ok, err)
	}
	message, lease := uuid.NewV7(), at.Add(time.Minute+time.Second)
	first, ok, err := s.ClaimDueCallImport(ctx, at.Add(time.Minute), lease, message)
	if err != nil || !ok || first.ID != sooner.ID || first.CallID != c.ID || first.Transcript != sooner.Transcript || first.Status != meetings.ImportPending ||
		first.Attempts != 1 || first.Error != "" || first.MessageID != message || !sameTime(first.NextAttemptAt, &lease) ||
		!first.CreatedAt.Equal(at) || !first.UpdatedAt.Equal(at) {
		t.Fatalf("the earliest due, queued afresh: %+v, %v, %v", first, ok, err)
	}
	again, ok, err := s.ClaimDueCallImport(ctx, lease, at.Add(time.Hour), uuid.NewV7())
	if err != nil || !ok || again.ID != later.ID {
		t.Fatalf("the next due: %+v, %v, %v", again, ok, err)
	}
	callImportFinished(t, s, first, lease)
	if err := s.DeleteCall(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if fresh, err := s.InsertCallImport(ctx, newCallImport(c.ID, "conferenceRecords/r/transcripts/t3", at)); !errors.Is(err, meetings.ErrNotFound) || fresh {
		t.Errorf("of a deleted call: %v, %v", fresh, err)
	}
	if i, ok, _ := s.ClaimDueCallImport(ctx, at.Add(2*time.Hour), at.Add(3*time.Hour), uuid.NewV7()); ok {
		t.Errorf("a deleted call's import was due: %+v", i)
	}
}

func callImportFinished(t *testing.T, s meetings.Store, claimed meetings.CallImport, lease time.Time) {
	ctx := t.Context()
	done := claimed
	done.Status, done.NextAttemptAt, done.UpdatedAt = meetings.ImportImported, nil, at.Add(time.Hour)
	if err := s.FinishCallImport(ctx, done, at); !errors.Is(err, batchworker.ErrLeaseLost) {
		t.Errorf("under another lease: %v", err)
	}
	if err := s.FinishCallImport(ctx, done, lease); err != nil {
		t.Fatal(err)
	}
	gone := done
	gone.ID = uuid.NewV7()
	if err := s.FinishCallImport(ctx, gone, lease); err != nil {
		t.Errorf("an import that is gone: %v", err)
	}
	// The other's lease runs out at at+1h; the finished one is not due.
	next, ok, _ := s.ClaimDueCallImport(ctx, at.Add(2*time.Hour), at.Add(3*time.Hour), uuid.NewV7())
	if !ok || next.ID == claimed.ID || next.Attempts != 2 {
		t.Errorf("after finishing: %+v, %v", next, ok)
	}
}
