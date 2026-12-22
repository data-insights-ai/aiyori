// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package encryptiontest

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/mlsgroups"
)

// newGroup is the channel's first group at epoch 0.
func newGroup(channel uuid.UUID) mlsgroups.Group {
	info := GroupInfo(channel, 0)
	return mlsgroups.Group{ChannelID: channel, GroupInfo: info, InitialGroupInfo: info, StartedAt: at, UpdatedAt: at}
}

// grouped stores a group of a new channel and a device of each person.
func grouped(t *testing.T, s Stores, people ...uuid.UUID) (mlsgroups.Group, []devices.Device) {
	t.Helper()
	g := newGroup(uuid.NewV7())
	if err := s.Groups().InsertGroup(t.Context(), g); err != nil {
		t.Fatal(err)
	}
	var ds []devices.Device
	for _, p := range people {
		ds = append(ds, newDevice(p))
	}
	insertDevices(t, s.Devices(), ds...)
	return g, ds
}

func sameGroup(a, b mlsgroups.Group) bool {
	return a.ChannelID == b.ChannelID && a.Generation == b.Generation && a.Epoch == b.Epoch && bytes.Equal(a.GroupInfo, b.GroupInfo) &&
		bytes.Equal(a.InitialGroupInfo, b.InitialGroupInfo) && (a.StartedBy == nil) == (b.StartedBy == nil) && (a.StartedBy == nil || *a.StartedBy == *b.StartedBy) &&
		a.StartedAt.Equal(b.StartedAt) && a.UpdatedAt.Equal(b.UpdatedAt)
}

func seatID(s mlsgroups.Seat) uuid.UUID { return s.DeviceID }

func seatedGroups(t *testing.T, s Stores) {
	ctx, gs := t.Context(), s.Groups()
	if _, err := gs.Group(ctx, uuid.NewV7()); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("an unknown group: %v", err)
	}
	ada, bob := uuid.NewV7(), uuid.NewV7()
	g, ds := grouped(t, s, ada, ada, bob)
	if err := gs.InsertGroup(ctx, newGroup(g.ChannelID)); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("a second group of the channel: %v", err)
	}
	err := gs.InTx(ctx, func(ctx context.Context, tx mlsgroups.Store) error {
		reads := map[string]func(context.Context, uuid.UUID) (mlsgroups.Group, error){"plain": tx.Group, "update": tx.GroupForUpdate, "share": tx.GroupForShare}
		for name, read := range reads {
			if got, err := read(ctx, g.ChannelID); err != nil || !sameGroup(got, g) {
				t.Errorf("read for %s: %+v, %v", name, got, err)
			}
			if _, err := read(ctx, uuid.NewV7()); !errors.Is(err, encryption.ErrNotFound) {
				t.Errorf("an unknown one for %s: %v", name, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	next := g
	next.Generation, next.Epoch, next.GroupInfo, next.InitialGroupInfo = 1, 3, GroupInfo(g.ChannelID, 3), GroupInfo(g.ChannelID, 0)
	next.StartedBy, next.StartedAt, next.UpdatedAt = &bob, at.Add(time.Hour), at.Add(time.Hour)
	if err := gs.SetGroup(ctx, next); err != nil {
		t.Fatal(err)
	}
	if got, _ := gs.Group(ctx, g.ChannelID); !sameGroup(got, next) {
		t.Errorf("after the set: %+v", got)
	}
	none := newGroup(uuid.NewV7())
	if err := gs.SetGroup(ctx, none); err != nil {
		t.Errorf("setting none: %v", err)
	}
	if _, err := gs.Group(ctx, none.ChannelID); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("setting none made one: %v", err)
	}
	seats(t, s, g, ds)
}

// seats: by device, with their owners and revocations; a device seated
// once; a person's groups are those seating a device of theirs.
func seats(t *testing.T, s Stores, g mlsgroups.Group, ds []devices.Device) {
	ctx, gs := t.Context(), s.Groups()
	if err := gs.AddSeats(ctx, g.ChannelID, []uuid.UUID{ds[2].ID, ds[1].ID, ds[0].ID}); err != nil {
		t.Fatal(err)
	}
	if err := gs.AddSeats(ctx, g.ChannelID, []uuid.UUID{ds[0].ID}); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("seated twice: %v", err)
	}
	if err := gs.AddSeats(ctx, uuid.NewV7(), []uuid.UUID{ds[0].ID}); err == nil {
		t.Error("a seat of no group was stored")
	}
	if err := gs.AddSeats(ctx, g.ChannelID, []uuid.UUID{uuid.NewV7()}); err == nil {
		t.Error("a seat of no device was stored")
	}
	if err := s.Devices().RevokeDevice(ctx, ds[1].ID, at, testBytes(3, 64)); err != nil {
		t.Fatal(err)
	}
	list, err := gs.Seats(ctx, g.ChannelID)
	if err != nil || !slices.Equal(ids(list, seatID), []uuid.UUID{ds[0].ID, ds[1].ID, ds[2].ID}) || list[0].UserID != ds[0].UserID || list[0].Revoked ||
		!list[1].Revoked || list[2].UserID != ds[2].UserID {
		t.Errorf("the seats by device: %+v, %v", list, err)
	}
	other, _ := grouped(t, s)
	if err := gs.AddSeats(ctx, other.ChannelID, []uuid.UUID{ds[2].ID}); err != nil {
		t.Fatal(err)
	}
	bob := ds[2].UserID
	want := []uuid.UUID{g.ChannelID, other.ChannelID}
	if list, err := s.Devices().GroupsOf(ctx, bob); err != nil || !slices.Equal(list, want) {
		t.Errorf("bob's groups: %v, %v", list, err)
	}
	if list, _ := s.Devices().GroupsOf(ctx, uuid.NewV7()); len(list) != 0 {
		t.Errorf("a stranger's groups: %v", list)
	}
	if err := gs.RemoveSeats(ctx, g.ChannelID, []uuid.UUID{ds[0].ID, ds[2].ID}); err != nil {
		t.Fatal(err)
	}
	if err := gs.RemoveSeats(ctx, g.ChannelID, nil); err != nil {
		t.Errorf("removing none: %v", err)
	}
	if list, _ := gs.Seats(ctx, g.ChannelID); !slices.Equal(ids(list, seatID), []uuid.UUID{ds[1].ID}) {
		t.Errorf("after the removal: %+v", list)
	}
}

func newCommit(g mlsgroups.Group, d devices.Device, generation int32, epoch int64) mlsgroups.Commit {
	return mlsgroups.Commit{
		ChannelID: g.ChannelID, Generation: generation, Epoch: epoch, UserID: d.UserID, DeviceID: d.ID, Data: Commit(g.ChannelID, epoch, false),
		GroupInfo: GroupInfo(g.ChannelID, epoch+1), CreatedAt: at,
	}
}

func epochs(t *testing.T, gs mlsgroups.Store, g mlsgroups.Group, generation int32, from int64, limit int) []int64 {
	t.Helper()
	list, err := gs.CommitsSince(t.Context(), g.ChannelID, generation, from, limit)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]int64, len(list))
	for i, c := range list {
		out[i] = c.Epoch
	}
	return out
}

func commits(t *testing.T, s Stores) {
	ctx, gs := t.Context(), s.Groups()
	g, ds := grouped(t, s, uuid.NewV7())
	added := newCommit(g, ds[0], 0, 1)
	added.Added, added.External = []uuid.UUID{ds[0].ID}, true
	for _, c := range []mlsgroups.Commit{newCommit(g, ds[0], 0, 2), newCommit(g, ds[0], 0, 0), added, newCommit(g, ds[0], 1, 0)} {
		if err := gs.InsertCommit(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	if err := gs.InsertCommit(ctx, newCommit(g, ds[0], 0, 1)); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("a second commit from an epoch: %v", err)
	}
	if err := gs.InsertCommit(ctx, newCommit(newGroup(uuid.NewV7()), ds[0], 0, 0)); err == nil {
		t.Error("a commit of no group was stored")
	}
	if got := epochs(t, gs, g, 0, 0, 10); !slices.Equal(got, []int64{0, 1, 2}) {
		t.Errorf("by epoch: %v", got)
	}
	if got := epochs(t, gs, g, 0, 1, 1); !slices.Equal(got, []int64{1}) {
		t.Errorf("from 1, at most one: %v", got)
	}
	list, _ := gs.CommitsSince(ctx, g.ChannelID, 0, 1, 1)
	if c := list[0]; c.UserID != added.UserID || c.DeviceID != added.DeviceID || !bytes.Equal(c.Data, added.Data) || !bytes.Equal(c.GroupInfo, added.GroupInfo) ||
		!slices.Equal(c.Added, added.Added) || len(c.Removed) != 0 || !c.External || !c.CreatedAt.Equal(at) {
		t.Errorf("as inserted: %+v", c)
	}
	if err := gs.DeleteCommitsFrom(ctx, g.ChannelID, 0, 1); err != nil {
		t.Fatal(err)
	}
	if got := epochs(t, gs, g, 0, 0, 10); !slices.Equal(got, []int64{0}) {
		t.Errorf("after the rollback: %v", got)
	}
	if err := gs.DeleteCommitsBefore(ctx, g.ChannelID, 1); err != nil {
		t.Fatal(err)
	}
	if left, kept := epochs(t, gs, g, 0, 0, 10), epochs(t, gs, g, 1, 0, 10); len(left) != 0 || !slices.Equal(kept, []int64{0}) {
		t.Errorf("after the expiry: %v and %v", left, kept)
	}
}

// commitPages: a page ends before its bytes pass MaxCommitPageBytes, but
// always holds one commit; the changes are listed whole.
func commitPages(t *testing.T, s Stores) {
	ctx, gs := t.Context(), s.Groups()
	g, ds := grouped(t, s, uuid.NewV7())
	for epoch := range int64(5) {
		c := newCommit(g, ds[0], 0, epoch)
		c.Data, c.GroupInfo, c.Added = make([]byte, mlsgroups.MaxMessage), make([]byte, mlsgroups.MaxMessage), []uuid.UUID{ds[0].ID}
		if epoch == 4 {
			c.Data = make([]byte, mlsgroups.MaxCommitPageBytes)
		}
		if err := gs.InsertCommit(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	for from, want := range map[int64][]int64{0: {0, 1}, 2: {2, 3}, 3: {3}, 4: {4}, 5: {}} {
		if got := epochs(t, gs, g, 0, from, mlsgroups.MaxCommitPage); !slices.Equal(got, want) {
			t.Errorf("the page from %d: %v, want %v", from, got, want)
		}
	}
	list, err := gs.CommitChanges(ctx, g.ChannelID, 0, 1)
	if err != nil || len(list) != 4 {
		t.Fatalf("the changes from 1: %d, %v; want 4", len(list), err)
	}
	if c := list[0]; c.Epoch != 1 || c.UserID != ds[0].UserID || c.DeviceID != ds[0].ID || !slices.Equal(c.Added, []uuid.UUID{ds[0].ID}) ||
		len(c.Removed) != 0 || c.Data != nil || c.GroupInfo != nil {
		t.Errorf("a change: epoch %d by %s on %s, added %v, %d bytes", c.Epoch, c.UserID, c.DeviceID, c.Added, len(c.Data)+len(c.GroupInfo))
	}
}

func welcomeID(w mlsgroups.Welcome) uuid.UUID { return w.ID }

func welcomes(t *testing.T, s Stores) {
	ctx, gs := t.Context(), s.Groups()
	g, ds := grouped(t, s, uuid.NewV7(), uuid.NewV7())
	newWelcome := func(d devices.Device, epoch int64) mlsgroups.Welcome {
		return mlsgroups.Welcome{ID: uuid.NewV7(), ChannelID: g.ChannelID, DeviceID: d.ID, Epoch: epoch, Data: []byte("test welcome"), CreatedAt: at}
	}
	first, second, others := newWelcome(ds[0], 2), newWelcome(ds[0], 1), newWelcome(ds[1], 3)
	for _, w := range []mlsgroups.Welcome{second, others, first} {
		if err := gs.InsertWelcome(ctx, w); err != nil {
			t.Fatal(err)
		}
	}
	if err := gs.InsertWelcome(ctx, newWelcome(devices.Device{ID: uuid.NewV7()}, 1)); err == nil {
		t.Error("a welcome of no device was stored")
	}
	list, err := gs.WelcomesOf(ctx, ds[0].ID)
	if err != nil || !slices.Equal(ids(list, welcomeID), []uuid.UUID{first.ID, second.ID}) || list[0].Epoch != 2 || !bytes.Equal(list[0].Data, first.Data) ||
		list[0].ChannelID != g.ChannelID || !list[0].CreatedAt.Equal(at) {
		t.Errorf("the device's, by id: %+v, %v", list, err)
	}
	if err := gs.DeleteWelcome(ctx, ds[1].ID, first.ID); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("another device's: %v", err)
	}
	if err := gs.DeleteWelcome(ctx, ds[0].ID, second.ID); err != nil {
		t.Fatal(err)
	}
	if err := gs.DeleteWelcome(ctx, ds[0].ID, second.ID); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
	if err := gs.DeleteWelcomesAfter(ctx, g.ChannelID, 2); err != nil {
		t.Fatal(err)
	}
	if list, _ := gs.WelcomesOf(ctx, ds[1].ID); len(list) != 0 {
		t.Errorf("a welcome past the rollback: %+v", list)
	}
	if list, _ := gs.WelcomesOf(ctx, ds[0].ID); len(list) != 1 {
		t.Errorf("a welcome into the epoch kept: %+v", list)
	}
	if err := s.Devices().RevokeDevice(ctx, ds[0].ID, at, testBytes(3, 64)); err != nil {
		t.Fatal(err)
	}
	if list, _ := gs.WelcomesOf(ctx, ds[0].ID); len(list) != 0 {
		t.Errorf("a revoked device's: %+v", list)
	}
}
