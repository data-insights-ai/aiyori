// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetingstest

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/runtime/v2/batchworker"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

func feeds(t *testing.T, open Opener) {
	s := open(t)
	ctx := t.Context()
	putApp(t, s, meetings.ToolZoom)
	channel, other := uuid.NewV7(), uuid.NewV7()
	f, second, elsewhere := newFeed(channel, "host-1"), newFeed(channel, "host-2"), newFeed(other, "host-1")
	refused := at
	f.AssistantKeyID, f.RefusedAt = uuid.NewV7(), &refused
	elsewhere.CreatedBy = f.CreatedBy
	insertFeed(t, s, second, f, elsewhere)
	got, err := s.Feed(ctx, f.ID)
	if err != nil || got.ChannelID != channel || got.Tool != f.Tool || got.AccountID != f.AccountID || got.AssistantID != f.AssistantID ||
		got.AssistantKeyID != (uuid.UUID{}) || got.MeetingID != f.MeetingID || got.RemoteUserID != f.RemoteUserID || !bytes.Equal(got.Sealed, f.Sealed) ||
		!sameTime(got.ExpiresAt, f.ExpiresAt) || !got.RefreshedAt.Equal(at) || got.RefusedAt != nil || got.CreatedBy != f.CreatedBy || !got.CreatedAt.Equal(at) {
		t.Errorf("as inserted, with no key and no refusal: %+v, %v", got, err)
	}
	if _, err := s.Feed(ctx, uuid.NewV7()); !errors.Is(err, meetings.ErrNotFound) {
		t.Errorf("an unknown feed: %v", err)
	}
	if list, err := s.FeedsOfChannel(ctx, channel); err != nil || !slices.Equal(ids(list, feedID), []uuid.UUID{f.ID, second.ID}) {
		t.Errorf("the channel's, oldest first: %+v, %v", list, err)
	}
	if list, err := s.FeedsOfUser(ctx, meetings.ToolZoom, "host-1"); err != nil || !slices.Equal(ids(list, feedID), []uuid.UUID{f.ID, elsewhere.ID}) {
		t.Errorf("host-1's: %+v, %v", list, err)
	}
	if list, err := s.FeedsCreatedBy(ctx, f.CreatedBy); err != nil || !slices.Equal(ids(list, feedID), []uuid.UUID{f.ID, elsewhere.ID}) {
		t.Errorf("its creator's: %+v, %v", list, err)
	}
	feedUpdated(t, s, f)
	feedRefreshed(t, s, f, second, elsewhere)
	if err := s.DeleteFeed(ctx, f.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteFeed(ctx, f.ID); !errors.Is(err, meetings.ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
}

// feedUpdated: an update changes the assistant, its key and the meeting
// and keeps the rest.
func feedUpdated(t *testing.T, s meetings.Store, f meetings.Feed) {
	ctx := t.Context()
	change := newFeed(uuid.NewV7(), "host-9")
	change.ID, change.AssistantID, change.AssistantKeyID, change.MeetingID = f.ID, uuid.NewV7(), uuid.NewV7(), "inst-1"
	if err := s.UpdateFeed(ctx, change); err != nil {
		t.Fatal(err)
	}
	got, err := s.Feed(ctx, f.ID)
	if err != nil || got.AssistantID != change.AssistantID || got.AssistantKeyID != change.AssistantKeyID || got.MeetingID != "inst-1" ||
		got.ChannelID != f.ChannelID || got.RemoteUserID != f.RemoteUserID || got.CreatedBy != f.CreatedBy || got.AccountID != f.AccountID {
		t.Errorf("after the update: %+v, %v", got, err)
	}
	change.AssistantID, change.AssistantKeyID, change.MeetingID = uuid.UUID{}, uuid.UUID{}, ""
	if err := s.UpdateFeed(ctx, change); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Feed(ctx, f.ID); got.AssistantID != (uuid.UUID{}) || got.AssistantKeyID != (uuid.UUID{}) || got.MeetingID != "" {
		t.Errorf("after clearing them: %+v", got)
	}
	change.ID = uuid.NewV7()
	if err := s.UpdateFeed(ctx, change); !errors.Is(err, meetings.ErrNotFound) {
		t.Errorf("an update of none: %v", err)
	}
}

// feedRefreshed: a refusal counts once and takes the feed off the list
// to refresh until new tokens end it.
func feedRefreshed(t *testing.T, s meetings.Store, f, older, other meetings.Feed) {
	ctx := t.Context()
	for _, when := range []time.Time{at.Add(time.Minute), at.Add(time.Hour)} {
		if err := s.RefuseFeed(ctx, f.ID, when); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RefuseFeed(ctx, uuid.NewV7(), at); err != nil {
		t.Errorf("refusing none: %v", err)
	}
	if got, _ := s.Feed(ctx, f.ID); got.RefusedAt == nil || !got.RefusedAt.Equal(at.Add(time.Minute)) {
		t.Errorf("the first refusal stays: %+v", got)
	}
	renewed := at.Add(-time.Hour)
	if _, err := s.RefreshFeed(ctx, other.ID, func(cur meetings.Feed) (*meetings.Feed, error) {
		cur.RefreshedAt = renewed
		return &cur, nil
	}); err != nil {
		t.Fatal(err)
	}
	if due, err := s.FeedsToRefresh(ctx, at.Add(time.Second), 10); err != nil || !slices.Equal(ids(due, feedID), []uuid.UUID{other.ID, older.ID}) {
		t.Errorf("not refused, oldest first: %+v, %v", due, err)
	}
	if due, _ := s.FeedsToRefresh(ctx, at.Add(time.Second), 1); len(due) != 1 || due[0].ID != other.ID {
		t.Errorf("up to the limit: %+v", due)
	}
	if due, _ := s.FeedsToRefresh(ctx, renewed, 10); len(due) != 0 {
		t.Errorf("issued at the time asked: %+v", due)
	}
	feedRenewed(t, s, f)
}

// feedRenewed: RefreshFeed hands the feed as stored to renew and stores
// what it returns; nil or a failure keeps the tokens.
func feedRenewed(t *testing.T, s meetings.Store, f meetings.Feed) {
	ctx := t.Context()
	got, err := s.RefreshFeed(ctx, f.ID, func(meetings.Feed) (*meetings.Feed, error) { return nil, nil })
	if err != nil || !bytes.Equal(got.Sealed, f.Sealed) || got.RefusedAt == nil {
		t.Errorf("kept: %+v, %v", got, err)
	}
	boom := errors.New("boom")
	if _, err := s.RefreshFeed(ctx, f.ID, func(meetings.Feed) (*meetings.Feed, error) { return nil, boom }); !errors.Is(err, boom) {
		t.Errorf("a failed renewal: %v", err)
	}
	expires := at.Add(2 * time.Hour)
	got, err = s.RefreshFeed(ctx, f.ID, func(cur meetings.Feed) (*meetings.Feed, error) {
		if !bytes.Equal(cur.Sealed, f.Sealed) {
			t.Errorf("renew got %+v", cur)
		}
		cur.Sealed, cur.ExpiresAt, cur.RefreshedAt = []byte("test sealed tokens 2"), &expires, at.Add(time.Hour)
		return &cur, nil
	})
	if err != nil || string(got.Sealed) != "test sealed tokens 2" || got.RefusedAt != nil {
		t.Errorf("renewed: %+v, %v", got, err)
	}
	stored, _ := s.Feed(ctx, f.ID)
	if string(stored.Sealed) != "test sealed tokens 2" || !sameTime(stored.ExpiresAt, &expires) ||
		!stored.RefreshedAt.Equal(at.Add(time.Hour)) || stored.RefusedAt != nil {
		t.Errorf("stored after the renewal: %+v", stored)
	}
	if _, err := s.RefreshFeed(ctx, uuid.NewV7(), func(cur meetings.Feed) (*meetings.Feed, error) { return &cur, nil }); !errors.Is(err, meetings.ErrNotFound) {
		t.Errorf("an unknown feed: %v", err)
	}
}

func newImport(f meetings.Feed, meeting string, due time.Time) meetings.Import {
	return meetings.Import{
		ID: uuid.NewV7(), FeedID: f.ID, ChannelID: f.ChannelID, MeetingID: meeting, KeyID: uuid.NewV7(), Status: meetings.ImportPending,
		NextAttemptAt: &due, CreatedAt: due, UpdatedAt: due,
	}
}

func insertImport(t *testing.T, s meetings.Store, is ...meetings.Import) {
	t.Helper()
	for _, i := range is {
		if fresh, err := s.InsertImport(t.Context(), i); err != nil || !fresh {
			t.Fatalf("insert %s: %v, %v", i.MeetingID, fresh, err)
		}
	}
}

func importID(i meetings.Import) uuid.UUID { return i.ID }

func imports(t *testing.T, open Opener) {
	s := open(t)
	ctx := t.Context()
	putApp(t, s, meetings.ToolZoom)
	f := newFeed(uuid.NewV7(), "host-1")
	insertFeed(t, s, f)
	later, sooner := newImport(f, "meeting-1", at.Add(time.Minute)), newImport(f, "meeting-2", at)
	later.Attempts, later.Error, later.MessageID, later.Instance, later.UpdatedAt = 3, "old", uuid.NewV7(), "inst", at.Add(time.Hour)
	insertImport(t, s, later, sooner)
	if fresh, err := s.InsertImport(ctx, newImport(f, "meeting-1", at)); err != nil || fresh {
		t.Errorf("a meeting asked for twice: %v, %v", fresh, err)
	}
	other := f
	other.ID = uuid.NewV7()
	if _, err := s.InsertImport(ctx, newImport(other, "meeting-1", at)); err == nil {
		t.Error("an import of no feed was stored")
	}
	list, err := s.Imports(ctx, f.ID, uuid.Max(), 10)
	if err != nil || !slices.Equal(ids(list, importID), []uuid.UUID{sooner.ID, later.ID}) {
		t.Fatalf("newest first: %+v, %v", list, err)
	}
	got := list[1]
	if got.ChannelID != f.ChannelID || got.KeyID != later.KeyID || got.Status != meetings.ImportPending || got.Attempts != 0 || got.Error != "" ||
		got.MessageID != (uuid.UUID{}) || got.Instance != "" || !sameTime(got.NextAttemptAt, later.NextAttemptAt) || !got.CreatedAt.Equal(later.CreatedAt) ||
		!got.UpdatedAt.Equal(later.CreatedAt) {
		t.Errorf("as queued, not yet attempted: %+v", got)
	}
	if page, _ := s.Imports(ctx, f.ID, sooner.ID, 10); len(page) != 1 || page[0].ID != later.ID {
		t.Errorf("behind the cursor: %+v", page)
	}
	if page, _ := s.Imports(ctx, f.ID, uuid.Max(), 1); len(page) != 1 || page[0].ID != sooner.ID {
		t.Errorf("up to the limit: %+v", page)
	}
	importClaimed(t, s, sooner, later)
	importAskedAgain(t, s, sooner, later)
	importInstance(t, s, sooner, later)
	importsPruned(t, s, f, sooner, later)
}

// importClaimed: the earliest due first, an attempt counted, its message
// fixed at the first claim, an outcome stored only under the lease.
func importClaimed(t *testing.T, s meetings.Store, sooner, later meetings.Import) {
	ctx := t.Context()
	if _, ok, err := s.ClaimDueImport(ctx, at.Add(-time.Second), at.Add(time.Hour), uuid.NewV7()); err != nil || ok {
		t.Errorf("claimed before it was due: %v, %v", ok, err)
	}
	message, lease := uuid.NewV7(), at.Add(time.Minute+time.Second)
	first, ok, err := s.ClaimDueImport(ctx, at.Add(time.Minute), lease, message)
	if err != nil || !ok || first.ID != sooner.ID || first.Attempts != 1 || first.MessageID != message ||
		!sameTime(first.NextAttemptAt, &lease) || first.KeyID != sooner.KeyID {
		t.Fatalf("the earliest due: %+v, %v, %v", first, ok, err)
	}
	if next, ok, _ := s.ClaimDueImport(ctx, at.Add(time.Minute), at.Add(time.Hour), uuid.NewV7()); !ok || next.ID != later.ID {
		t.Fatalf("the next, while the first is leased: %+v", next)
	}
	again, ok, err := s.ClaimDueImport(ctx, lease, at.Add(time.Hour), uuid.NewV7())
	if err != nil || !ok || again.ID != sooner.ID || again.Attempts != 2 || again.MessageID != message {
		t.Fatalf("its lease ran out: %+v, %v, %v", again, ok, err)
	}
	done := again
	done.Status, done.Error, done.NextAttemptAt, done.UpdatedAt = meetings.ImportFailed, "no transcript", nil, at.Add(time.Hour)
	if err := s.FinishImport(ctx, done, lease); !errors.Is(err, batchworker.ErrLeaseLost) {
		t.Errorf("under the old lease: %v", err)
	}
	if err := s.FinishImport(ctx, done, *again.NextAttemptAt); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishImport(ctx, done, *again.NextAttemptAt); !errors.Is(err, batchworker.ErrLeaseLost) {
		t.Errorf("finished twice: %v", err)
	}
	gone := done
	gone.ID = uuid.NewV7()
	if err := s.FinishImport(ctx, gone, at); err != nil {
		t.Errorf("an import that is gone: %v", err)
	}
	list, _ := s.Imports(ctx, sooner.FeedID, uuid.Max(), 10)
	if len(list) != 2 || list[0].Status != meetings.ImportFailed || list[0].Error != "no transcript" || list[0].NextAttemptAt != nil ||
		!list[0].UpdatedAt.Equal(done.UpdatedAt) || list[0].Attempts != 2 || list[0].MessageID != message {
		t.Errorf("finished: %+v", list)
	}
	if _, ok, _ := s.ClaimDueImport(ctx, at.Add(2*time.Hour), at.Add(3*time.Hour), uuid.NewV7()); !ok {
		t.Error("the other's lease ran out, it was not due again")
	}
	if i, ok, _ := s.ClaimDueImport(ctx, at.Add(2*time.Hour), at.Add(3*time.Hour), uuid.NewV7()); ok {
		t.Errorf("a finished import was due: %+v", i)
	}
}

// importAskedAgain: one that ended with an error is queued again under its
// message id for the key that asks now; a pending one is left alone, and
// so is one that ended well.
func importAskedAgain(t *testing.T, s meetings.Store, failed, pending meetings.Import) {
	ctx := t.Context()
	key, due := uuid.NewV7(), at.Add(-time.Hour)
	for name, id := range map[string]uuid.UUID{"pending": pending.ID, "unknown": uuid.NewV7()} {
		if again, err := s.RequeueImport(ctx, id, key, due); err != nil || again {
			t.Errorf("queued one that is %s: %v, %v", name, again, err)
		}
	}
	before, err := s.ImportOf(ctx, failed.FeedID, failed.MeetingID)
	if err != nil || before.ID != failed.ID {
		t.Fatalf("the feed's import: %+v, %v", before, err)
	}
	if again, err := s.RequeueImport(ctx, failed.ID, key, due); err != nil || !again {
		t.Fatalf("asked again: %v, %v", again, err)
	}
	got, err := s.ImportOf(ctx, failed.FeedID, failed.MeetingID)
	if err != nil || got.Status != meetings.ImportPending || got.Attempts != 0 || got.Error != "" || got.KeyID != key ||
		got.MessageID != before.MessageID || !sameTime(got.NextAttemptAt, &due) || !got.UpdatedAt.Equal(due) {
		t.Errorf("queued again: %+v, %v", got, err)
	}
	lease := at.Add(-30 * time.Minute)
	claimed, ok, err := s.ClaimDueImport(ctx, due, lease, uuid.NewV7())
	if err != nil || !ok || claimed.ID != failed.ID {
		t.Fatalf("due again: %+v, %v, %v", claimed, ok, err)
	}
	claimed.Status, claimed.NextAttemptAt = meetings.ImportImported, nil
	if err := s.FinishImport(ctx, claimed, lease); err != nil {
		t.Fatal(err)
	}
	if again, err := s.RequeueImport(ctx, failed.ID, uuid.UUID{}, due); err != nil || again {
		t.Errorf("queued one that ended well: %v, %v", again, err)
	}
	if _, err := s.ImportOf(ctx, failed.FeedID, "meeting-none"); !errors.Is(err, meetings.ErrNotFound) {
		t.Errorf("a meeting nobody asked for: %v", err)
	}
}

// importInstance: an occurrence is imported once per feed.
func importInstance(t *testing.T, s meetings.Store, a, b meetings.Import) {
	ctx := t.Context()
	for range 2 {
		if err := s.SetImportInstance(ctx, a.ID, "inst-1"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetImportInstance(ctx, b.ID, "inst-1"); !errors.Is(err, meetings.ErrConflict) {
		t.Errorf("a second import of the occurrence: %v", err)
	}
	if err := s.SetImportInstance(ctx, uuid.NewV7(), "inst-2"); err != nil {
		t.Errorf("an import that is gone: %v", err)
	}
	list, _ := s.Imports(ctx, a.FeedID, uuid.Max(), 10)
	if list[0].ID != a.ID || list[0].Instance != "inst-1" || list[1].Instance != "" {
		t.Errorf("the instances: %+v", list)
	}
}

// importsPruned: finished imports go once old, pending ones stay; a
// deleted feed takes its imports.
func importsPruned(t *testing.T, s meetings.Store, f meetings.Feed, finished, pending meetings.Import) {
	ctx := t.Context()
	// pending is leased until at+3h: due after fresh, and still pending.
	fresh := newImport(f, "meeting-3", at.Add(150*time.Minute))
	insertImport(t, s, fresh)
	claimed, ok, err := s.ClaimDueImport(ctx, at.Add(150*time.Minute), at.Add(4*time.Hour), uuid.NewV7())
	if err != nil || !ok || claimed.ID != fresh.ID {
		t.Fatalf("the fresh one: %+v, %v, %v", claimed, ok, err)
	}
	claimed.Status, claimed.NextAttemptAt = meetings.ImportImported, nil
	if err := s.FinishImport(ctx, claimed, at.Add(4*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n, err := s.DeleteImportsBefore(ctx, at.Add(2*time.Hour)); err != nil || n != 1 {
		t.Errorf("pruned %d, %v", n, err)
	}
	if left, _ := s.Imports(ctx, f.ID, uuid.Max(), 10); !slices.Equal(ids(left, importID), []uuid.UUID{fresh.ID, pending.ID}) {
		t.Errorf("left after pruning %s: %+v", finished.ID, left)
	}
	if err := s.DeleteFeed(ctx, f.ID); err != nil {
		t.Fatal(err)
	}
	if left, _ := s.Imports(ctx, f.ID, uuid.Max(), 10); len(left) != 0 {
		t.Errorf("a deleted feed's imports stay: %+v", left)
	}
}
