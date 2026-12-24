// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets_test

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/datasetstest"
)

var today = map[string]any{"day": "today"}

// calendar is a data set of the setting own, on a tool the admins released.
func calendar(t *testing.T, f team) datasets.View {
	t.Helper()
	admin, _ := f.Person(identity.RoleAdmin)
	f.Connections.Connected[f.adaID] = true
	in := datasetstest.Tickets(datasets.Settings{Audience: datasets.AudienceOwn, Source: &datasets.Source{Tool: datasetstest.CalendarTool, Arguments: today}})
	if _, err := f.Service.Create(f.ada, f.channel, in); !errors.Is(err, datasets.ErrInvalidInput) {
		t.Errorf("a tool no admin released: %v", err)
	}
	release := datasets.Policy{Limits: datasets.DefaultLimits, Tools: []string{datasetstest.CalendarTool, "calendar_create"}}
	if _, err := f.Service.SetPolicy(admin, release); err != nil {
		t.Fatal(err)
	}
	writes := in
	writes.Source = &datasets.Source{Tool: "calendar_create", Arguments: today}
	if _, err := f.Service.Create(f.ada, f.channel, writes); !errors.Is(err, datasets.ErrInvalidInput) {
		t.Errorf("a tool that writes: %v", err)
	}
	return f.DataSet(f.ada, f.channel, in)
}

// Nothing is called before the reader agreed to the tool with exactly its
// arguments; then each reads with their own connection, and no row is
// stored.
func TestOwnCallsNothingBeforeTheReaderAgreed(t *testing.T) {
	f := newTeam(t)
	d := calendar(t, f)
	if v := f.get(f.ada, d.ID); v.State != datasets.StateAgree {
		t.Errorf("before: %s", v.State)
	}
	if v := f.get(f.ben, d.ID); v.State != datasets.StateConnect {
		t.Errorf("without a connection: %s", v.State)
	}
	_, err := f.Service.Rows(f.ada, d.ID, uuid.UUID{}, 5)
	if !errors.Is(err, datasets.ErrAgreement) || len(f.Connections.Calls) != 0 {
		t.Errorf("rows before: %v, calls %v", err, f.Connections.Calls)
	}
	if _, err := f.Service.Agree(f.ada, d.ID, datasetstest.CalendarTool, map[string]any{"day": "ever"}); !errors.Is(err, datasets.ErrStale) {
		t.Errorf("agreed to something else: %v", err)
	}
	if v, err := f.Service.Agree(f.ada, d.ID, datasetstest.CalendarTool, today); err != nil || v.State != datasets.StateReady {
		t.Fatalf("agreed: %+v %v", v, err)
	}
	f.Connections.Answer[f.adaID] = `{"events":[{"day":"2026-12-24","note":"Lunch","open":"x"}],"more":false}`
	if rows := f.Rows(f.ada, d.ID); len(rows) != 1 || rows[0]["note"] != "Lunch" || rows[0]["open"] != nil {
		t.Errorf("rows %v", rows)
	}
	if want := []datasetstest.Call{{Person: f.adaID, Input: `{"day":"today"}`}}; !slices.Equal(f.Connections.Calls, want) {
		t.Errorf("calls %v", f.Connections.Calls)
	}
	if !slices.ContainsFunc(f.Audit.Entries(), func(e audit.Entry) bool { return e.Action == audit.DataSetSourceCalled && e.Actor == f.adaID }) {
		t.Error("the call is not on record")
	}
	if v := f.get(f.ada, d.ID); v.Rows != 0 {
		t.Errorf("stored %d rows", v.Rows)
	}
	if _, err := f.Service.Write(f.ada, d.ID, []map[string]any{{"open": 1.0}}); !errors.Is(err, datasets.ErrConflict) {
		t.Errorf("a write: %v", err)
	}
	// Other arguments ask each reader again.
	changed := &datasets.Source{Tool: datasetstest.CalendarTool, Arguments: map[string]any{"day": "week"}}
	if v, err := f.Service.Update(f.ada, d.ID, datasets.Change{Version: 1, Source: changed}); err != nil || v.State != datasets.StateAgree {
		t.Errorf("changed: %+v %v", v, err)
	}
}

// Changing to own drops the rows and detaches every workflow.
func TestChangingToOwnKeepsNoRow(t *testing.T) {
	f := newTeam(t)
	calendar(t, f)
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{}))
	w := f.flow(f.ada, f.adaID, d.ID)
	if _, err := f.Service.Fill(f.ada, fill(d.ID, w, 1.0)); err != nil {
		t.Fatal(err)
	}
	own := datasets.AudienceOwn
	v, err := f.Service.Update(f.ada, d.ID, datasets.Change{
		Version: 1, Audience: &own, Source: &datasets.Source{Tool: datasetstest.CalendarTool, Arguments: today},
	})
	if err != nil || v.Rows != 0 || !v.WrittenAt.IsZero() {
		t.Errorf("changed: %+v %v", v, err)
	}
	if _, err := f.Service.Fill(f.ada, fill(d.ID, w, 2.0)); !errors.Is(err, datasets.ErrDetached) {
		t.Errorf("its workflow: %v", err)
	}
}
