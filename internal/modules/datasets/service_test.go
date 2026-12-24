// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/datasetstest"
)

// Whoever may post creates a data set; it is empty until something is
// written, tells the channel's screens and is on record.
func TestADataSetIsCreatedAndFilled(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ben, f.channel, datasetstest.Tickets(datasets.Settings{}))
	if d.State != datasets.StateReady || !d.Manages || d.Rows != 0 || !d.WrittenAt.IsZero() || d.Audience != datasets.AudienceChannel {
		t.Errorf("created: %+v", d)
	}
	f.Write(f.eve, d.ID, map[string]any{"open": "12", "day": "2026-12-23", "note": "<b>x</b>"})
	rows := f.Rows(f.ada, d.ID)
	want := datasets.Cells{"open": 12.0, "day": "2026-12-23T00:00:00Z", "note": "<b>x</b>"}
	if len(rows) != 1 || len(rows[0]) != len(want) || rows[0]["open"] != want["open"] || rows[0]["day"] != want["day"] || rows[0]["note"] != want["note"] {
		t.Errorf("rows %v, want %v", rows, want)
	}
	v := f.get(f.eve, d.ID)
	if v.Manages || v.Rows != 1 || !v.WrittenAt.Equal(f.Now) {
		t.Errorf("as a member: %+v", v)
	}
	event := datasets.Event{ChannelID: f.channel, DataSetID: d.ID}
	if e := f.Store.Events(); !slices.Equal(e, []datasets.Event{event, event}) {
		t.Errorf("events %+v", e)
	}
	if !slices.ContainsFunc(f.Audit.Entries(), func(e audit.Entry) bool { return e.Action == audit.DataSetCreated && e.Actor == f.benID }) {
		t.Error("creating is not on record")
	}
}

// Outside the channel a data set does not exist.
func TestOutsideTheChannelThereIsNoDataSet(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{}))
	_, get := f.Service.Get(f.zoe, d.ID)
	_, rows := f.Service.Rows(f.zoe, d.ID, uuid.UUID{}, 5)
	_, write := f.Service.Write(f.zoe, d.ID, []map[string]any{{"open": 1.0}})
	for name, err := range map[string]error{"get": get, "rows": rows, "write": write, "delete": f.Service.Delete(f.zoe, d.ID)} {
		if !errors.Is(err, datasets.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := f.Service.List(f.zoe, f.channel, uuid.UUID{}, 5); !chat.Unreadable(err) {
		t.Errorf("list: %v", err)
	}
	if _, err := f.Service.Create(f.zoe, f.channel, datasetstest.Tickets(datasets.Settings{})); !chat.Unreadable(err) {
		t.Errorf("create: %v", err)
	}
}

// What does not fit is refused before anything is stored.
func TestADataSetIsChecked(t *testing.T) {
	f := newTeam(t)
	number := datasets.Column{Name: "n", Type: datasets.TypeNumber}
	for name, in := range map[string]datasets.New{
		"no name":            {Columns: []datasets.Column{number}},
		"no column":          {Name: "x"},
		"a column twice":     {Name: "x", Columns: []datasets.Column{number, number}},
		"an odd column":      {Name: "x", Columns: []datasets.Column{{Name: "a b", Type: datasets.TypeText}}},
		"an odd type":        {Name: "x", Columns: []datasets.Column{{Name: "a", Type: "date"}}},
		"an unknown key":     {Name: "x", Columns: []datasets.Column{number}, Key: "m"},
		"chosen without any": {Name: "x", Columns: []datasets.Column{number}, Settings: chosen()},
		"own without a tool": {Name: "x", Columns: []datasets.Column{number}, Settings: datasets.Settings{Audience: datasets.AudienceOwn}},
		"another audience":   {Name: "x", Columns: []datasets.Column{number}, Settings: datasets.Settings{Audience: "all"}},
	} {
		if _, err := f.Service.Create(f.ada, f.channel, in); !errors.Is(err, datasets.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	d := f.DataSet(f.ada, f.channel, datasetstest.Keyed())
	for name, cells := range map[string]map[string]any{
		"an unknown column": {"queue": "a", "x": 1},
		"no key":            {"open": 1.0},
		"no number":         {"queue": "a", "open": "many"},
		"no time":           {"queue": "a", "day": "today"},
		"too long":          {"queue": "a", "note": strings.Repeat("x", datasets.MaxRowBytes)},
	} {
		if _, err := f.Service.Write(f.ada, d.ID, []map[string]any{{"queue": "ok"}, cells}); !errors.Is(err, datasets.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if rows := f.Rows(f.ada, d.ID); len(rows) != 0 {
		t.Errorf("rows %v", rows)
	}
}

// A row replaces the one with the same key; while there are rows, columns
// are only added.
func TestARowReplacesTheOneOfItsKey(t *testing.T) {
	f := newTeam(t)
	d := f.DataSet(f.ada, f.channel, datasetstest.Keyed())
	f.Write(f.ada, d.ID, map[string]any{"queue": "a", "open": 1.0})
	f.Write(f.ada, d.ID, map[string]any{"queue": "b", "open": 2.0})
	f.Write(f.ada, d.ID, map[string]any{"queue": "a", "open": 3.0})
	rows := f.Rows(f.ada, d.ID)
	if len(rows) != 2 || rows[0]["open"] != 3.0 || rows[1]["open"] != 2.0 {
		t.Errorf("rows %v", rows)
	}
	_, err := f.Service.Update(f.ada, d.ID, datasets.Change{Version: 1, Columns: d.Columns[1:]})
	if !errors.Is(err, datasets.ErrConflict) {
		t.Errorf("a column less: %v", err)
	}
	more := append(slices.Clone(d.Columns), datasets.Column{Name: "more", Type: datasets.TypeText})
	v, err := f.Service.Update(f.ada, d.ID, datasets.Change{Version: 1, Columns: more})
	if err != nil || len(v.Columns) != 5 || v.Version != 2 {
		t.Errorf("a column more: %+v %v", v, err)
	}
	if _, err := f.Service.Update(f.ada, d.ID, datasets.Change{Version: 1, Name: new("x")}); !errors.Is(err, datasets.ErrStale) {
		t.Errorf("a change since: %v", err)
	}
}

// The creator and the channel's owners change and delete a data set;
// admins delete one too.
func TestWhoManagesADataSet(t *testing.T) {
	f := newTeam(t)
	admin, adminID := f.Person(identity.RoleAdmin)
	f.Joined(f.ada, f.channel, adminID)
	d := f.DataSet(f.ben, f.channel, datasetstest.Tickets(datasets.Settings{}))
	for i, c := range []struct {
		name string
		err  error
	}{{"Ben's", nil}, {"Ada's", nil}, {"Eve's", datasets.ErrForbidden}} {
		_, err := f.Service.Update([]context.Context{f.ben, f.ada, f.eve}[i], d.ID, datasets.Change{Version: i + 1, Name: &c.name})
		if !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
	if err := f.Service.Delete(f.eve, d.ID); !errors.Is(err, datasets.ErrForbidden) {
		t.Errorf("a member deletes: %v", err)
	}
	if err := f.Service.Delete(admin, d.ID); err != nil {
		t.Errorf("an admin deletes: %v", err)
	}
	if _, err := f.Service.Get(f.ada, d.ID); !errors.Is(err, datasets.ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
}

// Only a data set without rows that no workflow fills goes with
// DeleteUnused, also when its first row or its workflow comes while it is
// asked.
func TestOnlyAnUnusedDataSetIsDeletedAsUnused(t *testing.T) {
	for name, c := range map[string]struct {
		use func(f team, id uuid.UUID)
		// meanwhile says it is used between the look and the lock.
		meanwhile, gone bool
	}{
		"unused":              {func(team, uuid.UUID) {}, false, true},
		"a row":               {func(f team, id uuid.UUID) { f.Write(f.ben, id, map[string]any{"open": 1.0}) }, false, false},
		"a first row at once": {func(f team, id uuid.UUID) { f.Write(f.ben, id, map[string]any{"open": 1.0}) }, true, false},
		"a workflow at once":  {func(f team, id uuid.UUID) { f.flow(f.ben, f.benID, id) }, true, false},
	} {
		f := newTeam(t)
		d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{}))
		if c.meanwhile {
			f.Store.BeforeTx = func() { c.use(f, d.ID) }
		} else {
			c.use(f, d.ID)
		}
		deleted, err := f.Service.DeleteUnused(f.ada, d.ID)
		if err != nil || deleted != c.gone {
			t.Errorf("%s: deleted %v %v, want %v", name, deleted, err, c.gone)
		}
		_, err = f.Service.Get(f.ada, d.ID)
		if errors.Is(err, datasets.ErrNotFound) != c.gone {
			t.Errorf("%s: then %v", name, err)
		}
	}
	f := newTeam(t)
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{}))
	if _, err := f.Service.DeleteUnused(f.eve, d.ID); !errors.Is(err, datasets.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
}

// The policy bounds the data sets of a channel, their rows and the writes
// a minute, never above the operator's ceilings.
func TestLimits(t *testing.T) {
	f := newTeam(t, datasets.WithCeilings(datasets.Limits{PerChannel: 2, Rows: 3, WritesPerMinute: 4}))
	admin, _ := f.Person(identity.RoleAdmin)
	if _, err := f.Service.Policy(f.ada); !errors.Is(err, datasets.ErrForbidden) {
		t.Errorf("a member reads the policy: %v", err)
	}
	d := f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{}))
	f.DataSet(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{}))
	if _, err := f.Service.Create(f.ada, f.channel, datasetstest.Tickets(datasets.Settings{})); !errors.Is(err, datasets.ErrConflict) {
		t.Errorf("one too many: %v", err)
	}
	for i := range 4 {
		f.Write(f.ada, d.ID, map[string]any{"open": float64(i)})
	}
	if rows := f.Rows(f.ada, d.ID); len(rows) != 3 || rows[2]["open"] != 1.0 {
		t.Errorf("the oldest stays: %v", rows)
	}
	if _, err := f.Service.Write(f.ada, d.ID, []map[string]any{{"open": 5.0}}); !errors.Is(err, datasets.ErrTooMany) {
		t.Errorf("a write too many: %v", err)
	}
	f.Now = f.Now.Add(time.Minute)
	low := datasets.Policy{Limits: datasets.Limits{PerChannel: 3, Rows: 1, WritesPerMinute: 1}}
	if _, err := f.Service.SetPolicy(admin, low); !errors.Is(err, datasets.ErrInvalidInput) {
		t.Errorf("above the ceiling: %v", err)
	}
	set, err := f.Service.SetPolicy(admin, datasets.Policy{Limits: datasets.Limits{PerChannel: 1, Rows: 1, WritesPerMinute: 1}})
	if err != nil || set.Version != 1 {
		t.Fatalf("set: %+v %v", set, err)
	}
	f.Write(f.ada, d.ID, map[string]any{"open": 6.0})
	if rows := f.Rows(f.ada, d.ID); len(rows) != 1 {
		t.Errorf("rows %v", rows)
	}
	if _, err := f.Service.Write(f.ada, d.ID, []map[string]any{{"open": 7.0}}); !errors.Is(err, datasets.ErrTooMany) {
		t.Errorf("a write too many for the policy: %v", err)
	}
}
