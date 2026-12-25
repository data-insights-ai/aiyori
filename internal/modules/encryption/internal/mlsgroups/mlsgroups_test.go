// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mlsgroups_test

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/encryptiontest"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/mlsgroups"
)

var sealed = base64.StdEncoding.EncodeToString([]byte("PrivateMessage"))

// commit is a commit of device from epoch adding and removing devices.
func commit(channel, device uuid.UUID, epoch int64, added, removed []uuid.UUID) mlsgroups.NewCommit {
	c := mlsgroups.NewCommit{
		DeviceID: device, Epoch: epoch, Commit: encryptiontest.Commit(channel, epoch, false),
		GroupInfo: encryptiontest.GroupInfo(channel, epoch+1), Added: added, Removed: removed,
	}
	if len(added) > 0 {
		c.Welcome = []byte("welcome")
	}
	return c
}

// One commit per epoch wins; the loser hears the epoch and commits again
// from the next one. Commits are listed in their order.
func TestCommitsAreOrderedByEpoch(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada, bob := h.SetUp(), h.SetUp()
	adaPhone, bobLaptop := h.Device(ada), h.Device(bob, "kp1", "kp2")
	c := h.Encrypted(ada, bob)
	if _, err := h.Groups.Create(ada.Ctx, c.ID, adaPhone.ID, encryptiontest.GroupInfo(c.ID, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Groups.Create(bob.Ctx, c.ID, bobLaptop.ID, encryptiontest.GroupInfo(c.ID, 0)); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("a second group: %v", err)
	}
	kps, err := h.Groups.ClaimKeyPackages(ada.Ctx, c.ID, []uuid.UUID{bobLaptop.ID})
	if err != nil || string(kps[bobLaptop.ID]) != "kp1" {
		t.Fatalf("claim: %q, %v", kps, err)
	}
	g, err := h.Groups.Commit(ada.Ctx, c.ID, commit(c.ID, adaPhone.ID, 0, []uuid.UUID{bobLaptop.ID}, nil))
	if err != nil || g.Epoch != 1 {
		t.Fatalf("add bob: %+v, %v", g, err)
	}
	// A commit made from epoch 0 at the same time lost.
	if _, err := h.Groups.Commit(ada.Ctx, c.ID, commit(c.ID, adaPhone.ID, 0, nil, nil)); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("a commit from a past epoch: %v", err)
	}
	if _, err := h.Groups.Commit(bob.Ctx, c.ID, commit(c.ID, bobLaptop.ID, 1, nil, nil)); err != nil {
		t.Fatalf("bob's update: %v", err)
	}
	list, err := h.Groups.Commits(bob.Ctx, c.ID, 0, nil)
	if err != nil || len(list) != 2 || list[0].Epoch != 0 || list[1].Epoch != 1 || list[1].DeviceID != bobLaptop.ID {
		t.Errorf("commits: %+v, %v", list, err)
	}
	welcomes, err := h.Groups.Welcomes(bob.Ctx, bobLaptop.ID)
	if err != nil || len(welcomes) != 1 || welcomes[0].Epoch != 1 {
		t.Fatalf("welcomes: %+v, %v", welcomes, err)
	}
	if _, err := h.Groups.Welcomes(ada.Ctx, bobLaptop.ID); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("someone else's welcomes: %v", err)
	}
	if err := h.Groups.DeleteWelcome(bob.Ctx, bobLaptop.ID, welcomes[0].ID); err != nil {
		t.Error(err)
	}
	if got := eventsOf(h, encryption.DeviceWelcomed); len(got) != 1 || got[0].UserID != bob.ID || got[0].ChannelID != (uuid.UUID{}) {
		t.Errorf("welcomed: %+v", got)
	}
}

func eventsOf(h *encryptiontest.Harness, typ encryption.EventType) []encryption.Event {
	var out []encryption.Event
	for _, e := range h.Store.Events() {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

// Only members commit, from their own device in the group; they add
// only members' devices and remove only strays and their own.
func TestOnlyMembersCommitWhatTheChannelAllows(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada, bob, eve := h.SetUp(), h.SetUp(), h.SetUp()
	adaPhone, bobLaptop, evePhone := h.Device(ada), h.Device(bob), h.Device(eve)
	c := h.Encrypted(ada, bob)
	if _, err := h.Groups.Create(ada.Ctx, c.ID, adaPhone.ID, encryptiontest.GroupInfo(c.ID, 0)); err != nil {
		t.Fatal(err)
	}
	unwelcomed := commit(c.ID, adaPhone.ID, 0, []uuid.UUID{bobLaptop.ID}, nil)
	unwelcomed.Welcome = nil
	refused := map[string]struct {
		as   encryptiontest.Person
		in   mlsgroups.NewCommit
		want error
	}{
		"an outsider":                   {eve, commit(c.ID, evePhone.ID, 0, nil, nil), chat.ErrNotFound},
		"someone else's device":         {bob, commit(c.ID, adaPhone.ID, 0, nil, nil), encryption.ErrNotFound},
		"a device outside the group":    {bob, commit(c.ID, bobLaptop.ID, 0, nil, nil), encryption.ErrForbidden},
		"an outsider's device":          {ada, commit(c.ID, adaPhone.ID, 0, []uuid.UUID{evePhone.ID}, nil), encryption.ErrInvalidInput},
		"adding without a welcome":      {ada, unwelcomed, encryption.ErrInvalidInput},
		"a member's device, by another": {ada, commit(c.ID, adaPhone.ID, 0, nil, []uuid.UUID{bobLaptop.ID}), encryption.ErrConflict},
	}
	for name, tc := range refused {
		if _, err := h.Groups.Commit(tc.as.Ctx, c.ID, tc.in); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	if _, err := h.Groups.Commit(ada.Ctx, c.ID, commit(c.ID, adaPhone.ID, 0, []uuid.UUID{bobLaptop.ID}, nil)); err != nil {
		t.Fatal(err)
	}
	// Bob is still a member: his device is no stray, and ada may not drop it.
	if _, err := h.Groups.Commit(ada.Ctx, c.ID, commit(c.ID, adaPhone.ID, 1, nil, []uuid.UUID{bobLaptop.ID})); !errors.Is(err, encryption.ErrForbidden) {
		t.Errorf("removing a member's device: %v", err)
	}
}

// A member removed from the channel leaves a stray device: no message is
// admitted until a remaining member's commit removes it, and the removed
// member reads the group no more.
func TestARemovedMemberMustBeCommittedOut(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada, bob := h.SetUp(), h.SetUp()
	adaPhone, bobLaptop := h.Device(ada), h.Device(bob)
	c := h.Encrypted(ada, bob)
	if _, err := h.Groups.Create(ada.Ctx, c.ID, adaPhone.ID, encryptiontest.GroupInfo(c.ID, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Groups.Commit(ada.Ctx, c.ID, commit(c.ID, adaPhone.ID, 0, []uuid.UUID{bobLaptop.ID}, nil)); err != nil {
		t.Fatal(err)
	}
	post := func(epoch int64) error {
		_, err := h.Parts.Post(ada.Ctx, c.ID, chat.NewMessage{Sealed: &chat.Sealed{Ciphertext: sealed, Epoch: epoch}})
		return err
	}
	if err := post(0); !errors.Is(err, chat.ErrStaleEpoch) {
		t.Errorf("a past epoch: %v", err)
	}
	if err := post(1); err != nil {
		t.Fatalf("the current epoch: %v", err)
	}
	if err := h.Parts.RemoveMember(ada.Ctx, c.ID, bob.ID); err != nil {
		t.Fatal(err)
	}
	if err := post(1); !errors.Is(err, chat.ErrStaleEpoch) {
		t.Errorf("with bob's device still in the group: %v", err)
	}
	if r, err := h.Groups.Roster(ada.Ctx, c.ID); err != nil || len(r.Strays) != 1 || r.Strays[0] != bobLaptop.ID {
		t.Errorf("roster: %+v, %v", r, err)
	}
	if _, err := h.Groups.Commits(bob.Ctx, c.ID, 0, nil); err == nil {
		t.Error("the removed member reads the commits")
	}
	if _, err := h.Groups.Commit(ada.Ctx, c.ID, commit(c.ID, adaPhone.ID, 1, nil, []uuid.UUID{bobLaptop.ID})); err != nil {
		t.Fatalf("remove bob's device: %v", err)
	}
	if err := post(2); err != nil {
		t.Errorf("after the removal: %v", err)
	}
}

// A revoked device is a stray too, and a new device of a member joins by
// itself with an external commit.
func TestDevicesJoinByExternalCommitAndLeaveWhenRevoked(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada := h.SetUp()
	phone, laptop := h.Device(ada), h.Device(ada)
	c := h.Encrypted(ada)
	if _, err := h.Groups.Create(ada.Ctx, c.ID, phone.ID, encryptiontest.GroupInfo(c.ID, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Groups.Commit(ada.Ctx, c.ID, external(c.ID.String(), laptop, 0)); err != nil {
		t.Fatalf("external join: %v", err)
	}
	h.Revoke(ada, phone)
	if err := h.Groups.Admits(t.Context(), c.ID, 1, none); !errors.Is(err, chat.ErrStaleEpoch) {
		t.Errorf("with a revoked device in the group: %v", err)
	}
	// Members' browsers get the identity key's signature to check, not the
	// server's word.
	if r, err := h.Groups.Roster(ada.Ctx, c.ID); err != nil || len(r.Revoked) != 1 || r.Revoked[0].ID != phone.ID || len(r.Revoked[0].Revocation) != 64 {
		t.Errorf("revoked in the roster: %+v, %v", r.Revoked, err)
	}
	if _, err := h.Groups.Commit(ada.Ctx, c.ID, commit(c.ID, laptop.ID, 1, nil, []uuid.UUID{phone.ID})); err != nil {
		t.Fatal(err)
	}
	if err := h.Groups.Admits(t.Context(), c.ID, 2, none); err != nil {
		t.Errorf("after: %v", err)
	}
	// Out of the group, the revocation is still listed: a member's browser
	// that syncs only now keeps it all the same.
	if r, err := h.Groups.Roster(ada.Ctx, c.ID); err != nil || len(r.Revoked) != 1 || r.Revoked[0].ID != phone.ID {
		t.Errorf("revoked after leaving the group: %+v, %v", r.Revoked, err)
	}
	if got := eventsOf(h, encryption.DevicesChanged); len(got) < 2 || got[len(got)-2].ChannelID != c.ID {
		t.Errorf("devices changed: %+v", got)
	}
}

// none stores nothing: Admits only answers.
func none(context.Context, int32) error { return nil }

// A member cannot post what no browser processes as the next commit of
// the channel's group, which would stop everyone; a device another member
// removed may rejoin from its seat.
func TestOnlyACommitOfTheGroupAtItsEpochIsTaken(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada := h.SetUp()
	phone, laptop := h.Device(ada), h.Device(ada)
	c, other := h.Encrypted(ada), h.Encrypted(ada)
	if _, err := h.Groups.Create(ada.Ctx, c.ID, phone.ID, encryptiontest.GroupInfo(other.ID, 0)); !errors.Is(err, encryption.ErrInvalidInput) {
		t.Errorf("another group's GroupInfo: %v", err)
	}
	if _, err := h.Groups.Create(ada.Ctx, c.ID, phone.ID, encryptiontest.GroupInfo(c.ID, 0)); err != nil {
		t.Fatal(err)
	}
	application := encryptiontest.Commit(c.ID, 0, false)
	application[len(application)-2] = 1
	bad := map[string]func(*mlsgroups.NewCommit){
		"garbage":                 func(n *mlsgroups.NewCommit) { n.Commit = []byte("garbage") },
		"another group":           func(n *mlsgroups.NewCommit) { n.Commit = encryptiontest.Commit(other.ID, 0, false) },
		"another epoch":           func(n *mlsgroups.NewCommit) { n.Commit = encryptiontest.Commit(c.ID, 3, false) },
		"an application message":  func(n *mlsgroups.NewCommit) { n.Commit = application },
		"external, said internal": func(n *mlsgroups.NewCommit) { n.Commit = encryptiontest.Commit(c.ID, 0, true) },
		"a stale GroupInfo":       func(n *mlsgroups.NewCommit) { n.GroupInfo = encryptiontest.GroupInfo(c.ID, 0) },
		"a truncated GroupInfo":   func(n *mlsgroups.NewCommit) { n.GroupInfo = n.GroupInfo[:9] },
	}
	for name, spoil := range bad {
		n := commit(c.ID, phone.ID, 0, nil, nil)
		spoil(&n)
		if _, err := h.Groups.Commit(ada.Ctx, c.ID, n); !errors.Is(err, encryption.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	join := external(c.ID.String(), laptop, 0)
	if _, err := h.Groups.Commit(ada.Ctx, c.ID, join); err != nil {
		t.Fatal(err)
	}
	rejoin := external(c.ID.String(), laptop, 1)
	if _, err := h.Groups.Commit(ada.Ctx, c.ID, rejoin); err != nil {
		t.Errorf("a seated device rejoins: %v", err)
	}
}

// A device joins by itself only as itself, with its registered key: a
// member's leaf cannot name another's device, nor their own with a key
// nobody certified.
func TestADeviceJoinsOnlyAsItself(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada, bob := h.SetUp(), h.SetUp()
	phone, tablet, laptop := h.Device(ada), h.Device(ada), h.Device(bob)
	c := h.Encrypted(ada, bob)
	if _, err := h.Groups.Create(ada.Ctx, c.ID, phone.ID, encryptiontest.GroupInfo(c.ID, 0)); err != nil {
		t.Fatal(err)
	}
	otherKey, otherOwner := tablet, tablet
	otherKey.SignatureKey = laptop.SignatureKey
	otherOwner.UserID = bob.ID
	for name, leaf := range map[string]devices.Device{"another device": laptop, "another key": otherKey, "another owner": otherOwner} {
		join := external(c.ID.String(), tablet, 0)
		join.Commit = encryptiontest.JoinOf(c.ID.String(), 0, leaf)
		if _, err := h.Groups.Commit(ada.Ctx, c.ID, join); !errors.Is(err, encryption.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	truncated := external(c.ID.String(), tablet, 0)
	truncated.Commit = truncated.Commit[:len(truncated.Commit)-1]
	if _, err := h.Groups.Commit(ada.Ctx, c.ID, truncated); !errors.Is(err, encryption.ErrInvalidInput) {
		t.Errorf("a truncated commit: %v", err)
	}
	if _, err := h.Groups.Commit(ada.Ctx, c.ID, external(c.ID.String(), tablet, 0)); err != nil {
		t.Errorf("as itself: %v", err)
	}
}

// A member takes a device's KeyPackages at most so often, so nobody
// empties another's supply; another member, or another device, has its
// own count.
func TestKeyPackageClaimsAreLimited(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	h.Claims.Most = 2
	ada, bob, eve := h.SetUp(), h.SetUp(), h.SetUp()
	h.Device(ada)
	laptop, phone := h.Device(bob, "1", "2", "3", "4"), h.Device(bob, "p")
	c := h.Encrypted(ada, bob, eve)
	for range 2 {
		if _, err := h.Groups.ClaimKeyPackages(eve.Ctx, c.ID, []uuid.UUID{laptop.ID}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Groups.ClaimKeyPackages(eve.Ctx, c.ID, []uuid.UUID{laptop.ID}); !errors.Is(err, encryption.ErrRateLimited) {
		t.Errorf("a third claim: %v", err)
	}
	if _, err := h.Groups.ClaimKeyPackages(eve.Ctx, c.ID, []uuid.UUID{phone.ID}); err != nil {
		t.Errorf("another device: %v", err)
	}
	if _, err := h.Groups.ClaimKeyPackages(ada.Ctx, c.ID, []uuid.UUID{laptop.ID}); err != nil {
		t.Errorf("another member: %v", err)
	}
}

// A member nobody added does not join by external commit: only a member's
// add brings a new person in; their further devices then join by
// themselves.
func TestANewPersonComesInOnlyByAnAdd(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada, bob := h.SetUp(), h.SetUp()
	phone, laptop, tablet := h.Device(ada), h.Device(bob, "kp"), h.Device(bob)
	c := h.Encrypted(ada, bob)
	if _, err := h.Groups.Create(ada.Ctx, c.ID, phone.ID, encryptiontest.GroupInfo(c.ID, 0)); err != nil {
		t.Fatal(err)
	}
	group := c.ID.String()
	if _, err := h.Groups.Commit(bob.Ctx, c.ID, external(group, tablet, 0)); !errors.Is(err, encryption.ErrForbidden) {
		t.Errorf("uninvited: %v", err)
	}
	if _, err := h.Groups.Commit(ada.Ctx, c.ID, commit(c.ID, phone.ID, 0, []uuid.UUID{laptop.ID}, nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Groups.Commit(bob.Ctx, c.ID, external(group, tablet, 1)); err != nil {
		t.Errorf("a further device of someone added: %v", err)
	}
}
