// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mlsgroups_test

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/encryptiontest"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/mlsgroups"
)

// A member's reset starts the next generation with only their device in
// it: the old commits, welcomes and skips are not the new group's.
func TestAResetStartsTheNextGeneration(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada, bob, eve := h.SetUp(), h.SetUp(), h.SetUp()
	phone, bobLaptop, evePhone := h.Device(ada), h.Device(bob, "kp"), h.Device(eve)
	c := h.Encrypted(ada, bob)
	if _, err := h.Groups.Create(ada.Ctx, c.ID, phone.ID, encryptiontest.GroupInfo(c.ID, 0)); err != nil {
		t.Fatal(err)
	}
	for _, in := range []mlsgroups.NewCommit{commit(c.ID, phone.ID, 0, []uuid.UUID{bobLaptop.ID}, nil), commit(c.ID, phone.ID, 1, nil, nil)} {
		if _, err := h.Groups.Commit(ada.Ctx, c.ID, in); err != nil {
			t.Fatal(err)
		}
	}
	next := mlsgroups.GroupID(c.ID, 1)
	if _, err := h.Groups.Reset(bob.Ctx, c.ID, bobLaptop.ID, encryptiontest.GroupInfoOf(next, 0)); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("a reset with no reported commit: %v", err)
	}
	if _, err := h.Groups.Skip(bob.Ctx, c.ID, 1, bobLaptop.ID); err != nil {
		t.Fatal(err)
	}
	refuseResets(t, h, c.ID, map[string]refusedReset{
		"an outsider":            {eve, evePhone.ID, encryptiontest.GroupInfoOf(next, 0), chat.ErrNotFound},
		"the same generation":    {bob, bobLaptop.ID, encryptiontest.GroupInfo(c.ID, 0), encryption.ErrInvalidInput},
		"a generation too far":   {bob, bobLaptop.ID, encryptiontest.GroupInfoOf(mlsgroups.GroupID(c.ID, 2), 0), encryption.ErrInvalidInput},
		"an epoch after 0":       {bob, bobLaptop.ID, encryptiontest.GroupInfoOf(next, 1), encryption.ErrInvalidInput},
		"someone else's device":  {bob, phone.ID, encryptiontest.GroupInfoOf(next, 0), encryption.ErrNotFound},
		"a GroupInfo of nothing": {bob, bobLaptop.ID, nil, encryption.ErrInvalidInput},
	})
	g, err := h.Groups.Reset(bob.Ctx, c.ID, bobLaptop.ID, encryptiontest.GroupInfoOf(next, 0))
	if err != nil || g.Generation != 1 || g.Epoch != 0 || g.StartedBy == nil || *g.StartedBy != bob.ID {
		t.Fatalf("reset: %+v, %v", g, err)
	}
	if got := seats(t, h, c.ID); !slices.Equal(got, []uuid.UUID{bobLaptop.ID}) {
		t.Errorf("seats: %v", got)
	}
	listed(t, h, ada, c.ID, nil, 0)
	listed(t, h, ada, c.ID, new(int32(0)), 2)
	if w, err := h.Groups.Welcomes(bob.Ctx, bobLaptop.ID); err != nil || len(w) != 0 {
		t.Errorf("the old generation's welcomes: %+v, %v", w, err)
	}
	r, err := h.Groups.Roster(ada.Ctx, c.ID)
	if err != nil || r.Group.Generation != 1 || len(r.Skipped) != 0 || string(r.Group.GroupInfo) != string(encryptiontest.GroupInfoOf(next, 0)) {
		t.Errorf("roster: %+v, %v", r, err)
	}
	if last := h.Audit.Last(t); last.Action != audit.EncryptionGroupReset || last.Actor != bob.ID || last.Details["generation"] != "1" {
		t.Errorf("audit: %+v", last)
	}
	if got := eventsOf(h, encryption.GroupCommitted); len(got) == 0 || got[len(got)-1].ChannelID != c.ID {
		t.Errorf("committed: %+v", got)
	}
}

// After a reset, commits name the new generation's group id; the old
// one's is refused, and so is a first group made with a later id.
func TestCommitsNameTheGenerationsGroup(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada := h.SetUp()
	phone := h.Device(ada)
	c, other := h.Encrypted(ada), h.Encrypted(ada)
	_, err := h.Groups.Create(ada.Ctx, other.ID, phone.ID, encryptiontest.GroupInfoOf(mlsgroups.GroupID(other.ID, 1), 0))
	if !errors.Is(err, encryption.ErrInvalidInput) {
		t.Errorf("a first group of generation 1: %v", err)
	}
	if _, err := h.Groups.Create(ada.Ctx, c.ID, phone.ID, encryptiontest.GroupInfo(c.ID, 0)); err != nil {
		t.Fatal(err)
	}
	standing(t, h, ada, phone.ID, c.ID, ada, phone.ID)
	next := mlsgroups.GroupID(c.ID, 1)
	if _, err := h.Groups.Reset(ada.Ctx, c.ID, phone.ID, encryptiontest.GroupInfoOf(next, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Groups.Commit(ada.Ctx, c.ID, commit(c.ID, phone.ID, 0, nil, nil)); !errors.Is(err, encryption.ErrInvalidInput) {
		t.Errorf("a commit of the old group: %v", err)
	}
	in := mlsgroups.NewCommit{DeviceID: phone.ID, Commit: encryptiontest.CommitOf(next, 0, false), GroupInfo: encryptiontest.GroupInfoOf(next, 1)}
	if g, err := h.Groups.Commit(ada.Ctx, c.ID, in); err != nil || g.Epoch != 1 || g.Generation != 1 {
		t.Errorf("a commit of the new group: %+v, %v", g, err)
	}
}

// Only a device in the group resets it; a member resets a channel's group
// once a day, the channel's group is reset at most so often, and a
// channel without a group has none to reset.
func TestResetsAreLimited(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	h.Resets.Most = 2
	people, phones, c := seatedGroup(t, h, 3)
	ada, bob, carl := people[0], people[1], people[2]
	empty := h.Encrypted(ada)
	reset := func(as encryptiontest.Person, device uuid.UUID, generation int32) error {
		_, err := h.Groups.Reset(as.Ctx, c.ID, device, encryptiontest.GroupInfoOf(mlsgroups.GroupID(c.ID, generation), 0))
		return err
	}
	_, err := h.Groups.Reset(ada.Ctx, empty.ID, phones[0], encryptiontest.GroupInfoOf(mlsgroups.GroupID(empty.ID, 1), 0))
	if !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("no group: %v", err)
	}
	report(t, h, bob, phones[1], c.ID, 0, 1)
	if err := reset(ada, h.Device(ada).ID, 1); !errors.Is(err, encryption.ErrForbidden) {
		t.Errorf("a device outside the group: %v", err)
	}
	if err := reset(ada, phones[0], 1); err != nil {
		t.Fatal(err)
	}
	// ada adds bob's phone to the new group, whose commit he reports.
	addTo(t, h, ada, phones[0], c.ID, 1, phones[1])
	report(t, h, bob, phones[1], c.ID, 0, 1)
	if err := reset(ada, phones[0], 2); !errors.Is(err, encryption.ErrRateLimited) {
		t.Errorf("ada's second reset: %v", err)
	}
	if err := reset(bob, phones[1], 2); err != nil {
		t.Errorf("another member: %v", err)
	}
	addTo(t, h, bob, phones[1], c.ID, 2, phones[2])
	report(t, h, carl, phones[2], c.ID, 0, 1)
	if err := reset(carl, phones[2], 3); !errors.Is(err, encryption.ErrRateLimited) {
		t.Errorf("one more of the channel: %v", err)
	}
}

// addTo has as add the device to the channel's group of the generation
// from its epoch 0.
func addTo(t *testing.T, h *encryptiontest.Harness, as encryptiontest.Person, device, channelID uuid.UUID, generation int32, added uuid.UUID) {
	t.Helper()
	group := mlsgroups.GroupID(channelID, generation)
	in := mlsgroups.NewCommit{
		DeviceID: device, Commit: encryptiontest.CommitOf(group, 0, false), GroupInfo: encryptiontest.GroupInfoOf(group, 1),
		Added: []uuid.UUID{added}, Welcome: []byte("welcome"),
	}
	if _, err := h.Groups.Commit(as.Ctx, channelID, in); err != nil {
		t.Fatal(err)
	}
}

// standing has the poster commit from the group's current epoch and the
// reporter report that commit, which stands: one report skips nothing.
func standing(
	t *testing.T, h *encryptiontest.Harness, poster encryptiontest.Person, posterDevice, channelID uuid.UUID,
	reporter encryptiontest.Person, reporterDevice uuid.UUID,
) {
	t.Helper()
	g, err := h.Store.Groups().Group(t.Context(), channelID)
	if err != nil {
		t.Fatal(err)
	}
	group := mlsgroups.GroupID(channelID, g.Generation)
	in := mlsgroups.NewCommit{
		DeviceID: posterDevice, Epoch: g.Epoch,
		Commit: encryptiontest.CommitOf(group, g.Epoch, false), GroupInfo: encryptiontest.GroupInfoOf(group, g.Epoch+1),
	}
	if _, err := h.Groups.Commit(poster.Ctx, channelID, in); err != nil {
		t.Fatal(err)
	}
	report(t, h, reporter, reporterDevice, channelID, g.Epoch, g.Epoch+1)
}

// The generation a reset left keeps its commits for KeptGeneration, until
// the next reset: listed by its generation, any other is not found, and
// the first commit after the time deletes them.
func TestTheLeftGenerationsCommitsAreKeptAWhile(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada := h.SetUp()
	phone := h.Device(ada)
	c := h.Encrypted(ada)
	if _, err := h.Groups.Create(ada.Ctx, c.ID, phone.ID, encryptiontest.GroupInfo(c.ID, 0)); err != nil {
		t.Fatal(err)
	}
	h.MemberResets.Most = 3
	reported := func() bool {
		r, err := h.Groups.Roster(ada.Ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		return r.Reported
	}
	for generation := range int32(2) {
		if reported() {
			t.Errorf("generation %d: a report stands before any", generation)
		}
		standing(t, h, ada, phone.ID, c.ID, ada, phone.ID)
		if !reported() {
			t.Errorf("generation %d: the report does not stand", generation)
		}
		if _, err := h.Groups.Reset(ada.Ctx, c.ID, phone.ID, encryptiontest.GroupInfoOf(mlsgroups.GroupID(c.ID, generation+1), 0)); err != nil {
			t.Fatal(err)
		}
	}
	listed := func(generation int32) ([]mlsgroups.Commit, error) {
		return h.Groups.Commits(ada.Ctx, c.ID, 0, &generation)
	}
	if list, err := listed(1); err != nil || len(list) != 1 || list[0].Generation != 1 {
		t.Errorf("the left generation: %+v, %v", list, err)
	}
	if _, err := listed(0); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("an older generation: %v", err)
	}
	if _, err := listed(3); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("a later generation: %v", err)
	}
	if left, err := h.Store.Groups().CommitsSince(t.Context(), c.ID, 0, 0, mlsgroups.MaxCommitPage); err != nil || len(left) != 0 {
		t.Errorf("the first generation's commits after the second reset: %+v, %v", left, err)
	}
	h.Now = h.Now.Add(mlsgroups.KeptGeneration)
	if _, err := listed(1); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("past the time: %v", err)
	}
	standing(t, h, ada, phone.ID, c.ID, ada, phone.ID)
	if left, err := h.Store.Groups().CommitsSince(t.Context(), c.ID, 1, 0, mlsgroups.MaxCommitPage); err != nil || len(left) != 0 {
		t.Errorf("the left generation's commits after the next commit: %+v, %v", left, err)
	}
}

type refusedReset struct {
	as     encryptiontest.Person
	device uuid.UUID
	info   []byte
	want   error
}

func refuseResets(t *testing.T, h *encryptiontest.Harness, channelID uuid.UUID, refused map[string]refusedReset) {
	t.Helper()
	for name, tc := range refused {
		if _, err := h.Groups.Reset(tc.as.Ctx, channelID, tc.device, tc.info); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

// listed checks that the commits of the generation (the current one when
// nil) number want.
func listed(t *testing.T, h *encryptiontest.Harness, as encryptiontest.Person, channelID uuid.UUID, generation *int32, want int) {
	t.Helper()
	list, err := h.Groups.Commits(as.Ctx, channelID, 0, generation)
	if err != nil || len(list) != want {
		t.Errorf("commits of generation %v: %+v, %v; want %d", generation, list, err, want)
	}
}
