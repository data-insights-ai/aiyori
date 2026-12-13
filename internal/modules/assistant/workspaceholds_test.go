// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// exported are the texts of the person's workspace files in their export,
// old versions a legal hold keeps among them.
func (f *filing) exported(person uuid.UUID) []string {
	f.t.Helper()
	files, err := f.api.FilesOf(f.t.Context(), person)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []string
	for _, e := range files {
		out = append(out, e.Text)
	}
	slices.Sort(out)
	return out
}

// release lifts every hold and runs the api's round once the purge may
// take bytes no row names.
func (f *filing) release() {
	f.t.Helper()
	f.spaces.Hold(records.HeldScope{Channels: []uuid.UUID{}, Custodians: []uuid.UUID{}})
	f.now = f.now.Add(2 * time.Hour)
	if _, err := f.api.Sweep(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
}

// An overwrite in a held channel keeps the old version with its bytes, in
// the export of the person it was written for, while the assistant goes
// on with the new one; once the hold is released the old version goes.
func TestAWriteUnderALegalHoldKeepsTheOldVersion(t *testing.T) {
	f := newFiling(t)
	j := f.askIn(f.general, "plan it")
	f.writing(j)
	if err := f.client.Write(t.Context(), j.ReplyID, "plan.md", []byte("first")); err != nil {
		t.Fatal(err)
	}
	f.spaces.Hold(records.HeldScope{Channels: []uuid.UUID{f.general}, Custodians: []uuid.UUID{}})
	if err := f.client.Write(t.Context(), j.ReplyID, "plan.md", []byte("second")); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.stored(j, "plan.md"); got != "second" {
		t.Errorf("the assistant reads %q", got)
	}
	if got := f.exported(f.adaID); !slices.Equal(got, []string{"first", "second"}) {
		t.Errorf("under the hold: %q", got)
	}
	f.release()
	if got := f.exported(f.adaID); !slices.Equal(got, []string{"second"}) {
		t.Errorf("released: %q", got)
	}
}

// A command's removal of a custodian's file keeps it while the hold lasts.
func TestACommandsRemovalUnderALegalHoldKeepsTheFile(t *testing.T) {
	c := newCommanding(t, map[string]int{"offline": 1})
	c.writer.Rounds = []assistanttest.Round{
		{Calls: []runs.ToolCall{call("w", "write_file", map[string]any{"path": "data.csv", "content": "b\na\n"})}},
		{Calls: []runs.ToolCall{call("r", "run", map[string]any{"command": "rm data.csv"})}},
	}
	c.answer(c.askIn(c.general, "clean up"))
	started := c.runs.Started()
	if len(started) != 1 {
		t.Fatalf("%d runs", len(started))
	}
	c.spaces.Hold(records.HeldScope{Channels: []uuid.UUID{}, Custodians: []uuid.UUID{c.adaID}})
	if err := c.client.Apply(t.Context(), started[0], nil, []string{"data.csv"}); err != nil {
		t.Fatal(err)
	}
	if got := c.exported(c.adaID); !slices.Equal(got, []string{"b\na\n"}) {
		t.Errorf("under the hold: %q", got)
	}
	c.release()
	if got := c.exported(c.adaID); len(got) != 0 {
		t.Errorf("released: %q", got)
	}
}
