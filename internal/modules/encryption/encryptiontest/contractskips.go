// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package encryptiontest

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/mlsgroups"
)

func skipID(s mlsgroups.Skip) uuid.UUID { return s.ID }

func skipsAndReports(t *testing.T, s Stores) {
	ctx, gs := t.Context(), s.Groups()
	g, ds := grouped(t, s, uuid.NewV7(), uuid.NewV7())
	poster, reporter := ds[0], ds[1]
	newSkip := func(generation int32, created time.Time) mlsgroups.Skip {
		return mlsgroups.Skip{
			ID: uuid.NewV7(), ChannelID: g.ChannelID, Generation: generation, UserID: poster.UserID, DeviceID: poster.ID,
			ReportedBy: reporter.UserID, ReportedByDevice: reporter.ID, CreatedAt: created,
		}
	}
	oldest, older, newer, elsewhere := newSkip(0, at), newSkip(0, at.Add(time.Minute)), newSkip(0, at.Add(time.Minute)), newSkip(1, at.Add(time.Hour))
	for _, skip := range []mlsgroups.Skip{newer, oldest, elsewhere, older} {
		if err := gs.InsertSkip(ctx, skip); err != nil {
			t.Fatal(err)
		}
	}
	gone := newSkip(0, at)
	gone.ReportedByDevice = uuid.NewV7()
	if err := gs.InsertSkip(ctx, gone); err == nil {
		t.Error("a skip reported from no device was stored")
	}
	list, err := gs.Skips(ctx, g.ChannelID, 0, 10)
	newestFirst := []uuid.UUID{newer.ID, older.ID, oldest.ID}
	if err != nil || !slices.Equal(ids(list, skipID), newestFirst) || !list[2].CreatedAt.Equal(at) || list[2].ReportedByDevice != reporter.ID {
		t.Errorf("newest first, then by id: %+v, %v", list, err)
	}
	if list, _ := gs.Skips(ctx, g.ChannelID, 0, 1); len(list) != 1 || list[0].ID != newer.ID {
		t.Errorf("at most one: %+v", list)
	}
	for _, c := range []struct {
		user  uuid.UUID
		since time.Time
		want  int
	}{{poster.UserID, at.Add(time.Minute), 3}, {poster.UserID, at, 4}, {reporter.UserID, at, 0}} {
		if n, err := gs.CountSkipsOf(ctx, g.ChannelID, c.user, c.since); err != nil || n != c.want {
			t.Errorf("skips since %v: %d, %v; want %d", c.since, n, err, c.want)
		}
	}
	reports(t, gs, g, poster, reporter)
}

// reports: once per member and commit, its reporters by id, gone from
// an epoch on.
func reports(t *testing.T, gs mlsgroups.Store, g mlsgroups.Group, poster, reporter devices.Device) {
	ctx := t.Context()
	other := uuid.NewV7()
	newReport := func(epoch int64, by uuid.UUID) mlsgroups.Report {
		return mlsgroups.Report{
			ChannelID: g.ChannelID, Epoch: epoch, UserID: poster.UserID, DeviceID: poster.ID, ReportedBy: by, ReportedByDevice: reporter.ID, CreatedAt: at,
		}
	}
	for _, r := range []mlsgroups.Report{newReport(0, other), newReport(0, reporter.UserID), newReport(0, reporter.UserID), newReport(1, reporter.UserID)} {
		if err := gs.InsertReport(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if err := gs.InsertReport(ctx, mlsgroups.Report{ChannelID: uuid.NewV7(), DeviceID: poster.ID, ReportedByDevice: reporter.ID, CreatedAt: at}); err == nil {
		t.Error("a report in no group was stored")
	}
	want := []uuid.UUID{other, reporter.UserID}
	slices.SortFunc(want, uuid.UUID.Compare)
	if by, err := gs.Reporters(ctx, g.ChannelID, 0, 0); err != nil || !slices.Equal(by, want) {
		t.Errorf("the reporters by id, each once: %v, %v", by, err)
	}
	if ok, err := gs.HasReports(ctx, g.ChannelID, 0); err != nil || !ok {
		t.Errorf("reported in generation 0: %v, %v", ok, err)
	}
	if ok, _ := gs.HasReports(ctx, g.ChannelID, 1); ok {
		t.Error("reported in generation 1")
	}
	if err := gs.DeleteReportsFrom(ctx, g.ChannelID, 0, 1); err != nil {
		t.Fatal(err)
	}
	if by, _ := gs.Reporters(ctx, g.ChannelID, 0, 1); len(by) != 0 {
		t.Errorf("after the rollback: %v", by)
	}
	if by, _ := gs.Reporters(ctx, g.ChannelID, 0, 0); len(by) != 2 {
		t.Errorf("the commit before the rollback: %v", by)
	}
}
