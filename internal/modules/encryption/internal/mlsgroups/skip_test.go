// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mlsgroups_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/encryptiontest"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/mlsgroups"
)

// seats are the devices in the channel's group, in order.
func seats(t *testing.T, h *encryptiontest.Harness, channelID uuid.UUID) []uuid.UUID {
	t.Helper()
	list, err := h.Store.Groups().Seats(t.Context(), channelID)
	if err != nil {
		t.Fatal(err)
	}
	var out []uuid.UUID
	for _, s := range list {
		out = append(out, s.DeviceID)
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out
}

func sorted(ids ...uuid.UUID) []uuid.UUID {
	slices.SortFunc(ids, uuid.UUID.Compare)
	return ids
}

// external is a device's external commit from epoch of the group.
func external(group string, d devices.Device, epoch int64) mlsgroups.NewCommit {
	return mlsgroups.NewCommit{
		DeviceID: d.ID, Epoch: epoch, Commit: encryptiontest.JoinOf(group, epoch, d),
		GroupInfo: encryptiontest.GroupInfoOf(group, epoch+1), Added: []uuid.UUID{d.ID}, External: true,
	}
}

// seatedGroup is a channel of n people, each with a phone in its group:
// the first made it and added the others' phones from epoch 0.
func seatedGroup(t *testing.T, h *encryptiontest.Harness, n int) ([]encryptiontest.Person, []uuid.UUID, chat.ChannelView) {
	t.Helper()
	var people []encryptiontest.Person
	var phones []uuid.UUID
	for range n {
		p := h.SetUp()
		people, phones = append(people, p), append(phones, h.Device(p).ID)
	}
	c := h.Encrypted(people[0], people[1:]...)
	if _, err := h.Groups.Create(people[0].Ctx, c.ID, phones[0], encryptiontest.GroupInfo(c.ID, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Groups.Commit(people[0].Ctx, c.ID, commit(c.ID, phones[0], 0, phones[1:], nil)); err != nil {
		t.Fatal(err)
	}
	return people, phones, c
}

// report has p report the commit from epoch from their phone and checks
// the group's epoch after it.
func report(t *testing.T, h *encryptiontest.Harness, p encryptiontest.Person, phone, channelID uuid.UUID, epoch, want int64) mlsgroups.Group {
	t.Helper()
	g, err := h.Groups.Skip(p.Ctx, channelID, epoch, phone)
	if err != nil || g.Epoch != want {
		t.Fatalf("report of %d: %+v, %v; want epoch %d", epoch, g, err, want)
	}
	return g
}

// One report changes nothing; once a quorum of the others reported the
// commit, it and every later one are taken out: the epoch, the GroupInfo,
// the seats, the welcomes and the reports go back, the skip is listed
// with the commit's poster, and the next commit from the epoch is taken.
func TestAQuorumSkipsTheCommitAndEveryLaterOne(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	people, phones, c := seatedGroup(t, h, 3)
	ada, bob, carl, dan := people[0], people[1], people[2], h.SetUp()
	laptop, danPhone := h.Device(ada), h.Device(dan)
	h.Join(ada.Ctx, c.ID, dan.ID)
	group := mlsgroups.GroupID(c.ID, 0)
	for _, in := range []mlsgroups.NewCommit{
		external(group, laptop, 1),                                // 1: ada's laptop joins
		external(group, laptop, 2),                                // 2: and rejoins its seat
		commit(c.ID, phones[0], 3, []uuid.UUID{danPhone.ID}, nil), // 3: dan's phone added, welcomed
	} {
		if _, err := h.Groups.Commit(ada.Ctx, c.ID, in); err != nil {
			t.Fatalf("commit from %d: %v", in.Epoch, err)
		}
	}
	report(t, h, bob, phones[1], c.ID, 1, 4)
	report(t, h, bob, phones[1], c.ID, 1, 4) // counted once
	if r, err := h.Groups.Roster(ada.Ctx, c.ID); err != nil || len(r.Skipped) != 0 {
		t.Errorf("after one report: %+v, %v", r.Skipped, err)
	}
	g := report(t, h, carl, phones[2], c.ID, 1, 1)
	if string(g.GroupInfo) != string(encryptiontest.GroupInfo(c.ID, 1)) {
		t.Errorf("GroupInfo: %q", g.GroupInfo)
	}
	if got := seats(t, h, c.ID); !slices.Equal(got, sorted(phones...)) {
		t.Errorf("seats: %v", got)
	}
	if w, err := h.Groups.Welcomes(dan.Ctx, danPhone.ID); err != nil || len(w) != 0 {
		t.Errorf("the welcome of a skipped commit: %+v, %v", w, err)
	}
	if w, err := h.Groups.Welcomes(bob.Ctx, phones[1]); err != nil || len(w) != 1 {
		t.Errorf("the welcome of a kept commit: %+v, %v", w, err)
	}
	if left, err := h.Store.Groups().Reporters(t.Context(), c.ID, 0, 1); err != nil || len(left) != 0 {
		t.Errorf("reports left: %v, %v", left, err)
	}
	r, err := h.Groups.Roster(ada.Ctx, c.ID)
	if err != nil || len(r.Skipped) != 1 || r.Skipped[0].Epoch != 1 ||
		r.Skipped[0].UserID != ada.ID || r.Skipped[0].DeviceID != laptop.ID || r.Skipped[0].ReportedBy != carl.ID {
		t.Errorf("skipped: %+v, %v", r.Skipped, err)
	}
	last := h.Audit.Last(t)
	if last.Action != audit.EncryptionCommitSkipped || last.Details["user"] != ada.ID.String() || !strings.Contains(last.Details["reporters"], bob.ID.String()) {
		t.Errorf("audit: %+v", last)
	}
	if _, err := h.Groups.Skip(bob.Ctx, c.ID, 1, phones[1]); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("a report of a skipped commit: %v", err)
	}
	if err := h.Groups.Admits(t.Context(), c.ID, 1, none); err != nil {
		t.Errorf("a message in the epoch skipped back to: %v", err)
	}
	if _, err := h.Groups.Commit(ada.Ctx, c.ID, commit(c.ID, phones[0], 1, nil, nil)); err != nil {
		t.Errorf("the next commit from 1: %v", err)
	}
}

// The quorum is at least 2 of the others with a device in the group and
// more than half of them; a skip back to epoch 0 restores the GroupInfo
// the group started with.
func TestTheQuorumGrowsWithTheGroup(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	people, phones, c := seatedGroup(t, h, 3)
	report(t, h, people[1], phones[1], c.ID, 0, 1)
	if g := report(t, h, people[2], phones[2], c.ID, 0, 0); string(g.GroupInfo) != string(encryptiontest.GroupInfo(c.ID, 0)) {
		t.Errorf("GroupInfo: %q", g.GroupInfo)
	}
	if got := seats(t, h, c.ID); !slices.Equal(got, phones[:1]) {
		t.Errorf("seats: %v", got)
	}
	people, phones, c = seatedGroup(t, h, 6)
	report(t, h, people[1], phones[1], c.ID, 0, 1)
	report(t, h, people[2], phones[2], c.ID, 0, 1)
	report(t, h, people[3], phones[3], c.ID, 0, 0)
}

// A commit that removed devices, or one followed by such a commit, is
// never rolled back: the removed devices would read again.
func TestARemovalIsNeverRolledBack(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	people, phones, c := seatedGroup(t, h, 3)
	ada := people[0]
	laptop := h.Device(ada)
	for _, in := range []mlsgroups.NewCommit{external(mlsgroups.GroupID(c.ID, 0), laptop, 1), commit(c.ID, phones[0], 2, nil, []uuid.UUID{laptop.ID})} {
		if _, err := h.Groups.Commit(ada.Ctx, c.ID, in); err != nil {
			t.Fatal(err)
		}
	}
	for _, epoch := range []int64{2, 1} {
		for i, p := range people[1:] {
			if _, err := h.Groups.Skip(p.Ctx, c.ID, epoch, phones[i+1]); !errors.Is(err, encryption.ErrForbidden) {
				t.Errorf("a report of %d: %v", epoch, err)
			}
		}
		if left, err := h.Store.Groups().Reporters(t.Context(), c.ID, 0, epoch); err != nil || len(left) != 0 {
			t.Errorf("reports of %d kept: %v, %v", epoch, left, err)
		}
	}
	if g, err := h.Store.Groups().Group(t.Context(), c.ID); err != nil || g.Epoch != 3 {
		t.Errorf("group: %+v, %v", g, err)
	}
	if got := seats(t, h, c.ID); !slices.Equal(got, sorted(phones...)) {
		t.Errorf("seats: %v", got)
	}
}

// Only a member reports, from a device of theirs in the group.
func TestOnlyASeatedDeviceOfAMemberReports(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada, bob, eve := h.SetUp(), h.SetUp(), h.SetUp()
	phone, bobLaptop, evePhone := h.Device(ada), h.Device(bob), h.Device(eve)
	c := h.Encrypted(ada, bob)
	if _, err := h.Groups.Create(ada.Ctx, c.ID, phone.ID, encryptiontest.GroupInfo(c.ID, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Groups.Commit(ada.Ctx, c.ID, commit(c.ID, phone.ID, 0, nil, nil)); err != nil {
		t.Fatal(err)
	}
	refused := map[string]struct {
		as     encryptiontest.Person
		device uuid.UUID
		want   error
	}{
		"an outsider":                {eve, evePhone.ID, chat.ErrNotFound},
		"someone else's device":      {bob, phone.ID, encryption.ErrNotFound},
		"a device outside the group": {bob, bobLaptop.ID, encryption.ErrForbidden},
	}
	for name, tc := range refused {
		if _, err := h.Groups.Skip(tc.as.Ctx, c.ID, 0, tc.device); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

// One member reporting a poster's commits over and over neither keeps the
// poster from committing nor reports more than MaxReportsOfPoster times.
func TestOneMemberCannotLockAPosterOut(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	people, phones, c := seatedGroup(t, h, 3)
	ada, bob := people[0], people[1]
	for epoch := int64(1); epoch <= mlsgroups.MaxReportsOfPoster; epoch++ {
		if _, err := h.Groups.Commit(ada.Ctx, c.ID, commit(c.ID, phones[0], epoch, nil, nil)); err != nil {
			t.Fatal(err)
		}
		report(t, h, bob, phones[1], c.ID, epoch, epoch+1)
	}
	last := int64(mlsgroups.MaxReportsOfPoster + 1)
	if _, err := h.Groups.Commit(ada.Ctx, c.ID, commit(c.ID, phones[0], last, nil, nil)); err != nil {
		t.Errorf("the poster commits: %v", err)
	}
	if _, err := h.Groups.Skip(bob.Ctx, c.ID, last, phones[1]); !errors.Is(err, encryption.ErrRateLimited) {
		t.Errorf("one more report: %v", err)
	}
}

// A member whose commits were skipped MaxSkips times within the window
// commits and resets no more there; another member still commits.
func TestAMemberWhoseCommitsAreSkippedStops(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	people, phones, c := seatedGroup(t, h, 3)
	ada, bob, carl := people[0], people[1], people[2]
	for range mlsgroups.MaxSkips {
		if _, err := h.Groups.Commit(bob.Ctx, c.ID, commit(c.ID, phones[1], 1, nil, nil)); err != nil {
			t.Fatal(err)
		}
		report(t, h, ada, phones[0], c.ID, 1, 2)
		report(t, h, carl, phones[2], c.ID, 1, 1)
	}
	if _, err := h.Groups.Commit(bob.Ctx, c.ID, commit(c.ID, phones[1], 1, nil, nil)); !errors.Is(err, encryption.ErrRateLimited) {
		t.Errorf("after %d skips: %v", mlsgroups.MaxSkips, err)
	}
	if _, err := h.Groups.Reset(bob.Ctx, c.ID, phones[1], encryptiontest.GroupInfoOf(mlsgroups.GroupID(c.ID, 1), 0)); !errors.Is(err, encryption.ErrRateLimited) {
		t.Errorf("a reset after %d skips: %v", mlsgroups.MaxSkips, err)
	}
	if _, err := h.Groups.Commit(ada.Ctx, c.ID, commit(c.ID, phones[0], 1, nil, nil)); err != nil {
		t.Errorf("another member: %v", err)
	}
}
