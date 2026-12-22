// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
)

// expire ends the export as the sweep does once nothing began a step of it
// for export.Keep.
func (s *stepping) expire(t *testing.T) {
	t.Helper()
	if _, err := s.exports.Expire(t.Context(), s.Now.Add(2*export.Keep)); err != nil {
		t.Error(err)
	}
}

// change changes the stored export.
func (s *stepping) change(t *testing.T, edit func(*export.Export)) {
	t.Helper()
	e := s.export(t)
	edit(&e)
	if err := s.ExportStore.SaveExport(t.Context(), e); err != nil {
		t.Fatal(err)
	}
}

func (s *stepping) firstStep(t *testing.T) {
	t.Helper()
	if again, err := s.exports.Run(t.Context(), s.id); err != nil || !again {
		t.Fatalf("the first step: %v, %v", again, err)
	}
}

// A step whose export went on in another job removes nothing: the other
// writes under the same keys.
func TestAStepLeftBehindRemovesNothing(t *testing.T) {
	s := newStepping(t, large(3))
	s.firstStep(t)
	s.blobs.refuse = func(key string) bool {
		if strings.Contains(key, "/head-") {
			s.change(t, func(e *export.Export) { e.Steps++ })
		}
		return false
	}
	before := len(s.blobs.stored)
	if again, err := s.exports.Run(t.Context(), s.id); err == nil || again {
		t.Fatalf("the step left behind: %v, %v", again, err)
	}
	if e := s.export(t); len(s.blobs.stored) < before || e.State != export.StateRunning || e.Steps != 2 {
		t.Errorf("stored %v of %+v", s.blobs.stored, e)
	}
}

// An export that began a step is at work, however long ago it saved one:
// neither the sweep's end nor its resuming takes it.
func TestTheSweepLeavesAnExportAtWork(t *testing.T) {
	s := newStepping(t, large(3))
	s.firstStep(t)
	s.change(t, func(e *export.Export) { e.ProgressedAt = s.Now.Add(-2 * export.Keep) })
	swept := false
	s.blobs.refuse = func(key string) bool {
		if !swept {
			swept = true
			if n, err := s.exports.Expire(t.Context(), s.Now); err != nil || n != 0 {
				t.Errorf("expired %d, %v", n, err)
			}
			if err := s.exports.Resume(t.Context(), s.export(t).ProgressedAt.Add(time.Minute)); err != nil {
				t.Error(err)
			}
		}
		return false
	}
	if again, err := s.exports.Run(t.Context(), s.id); err != nil || !again || !swept {
		t.Fatalf("the step: %v, %v, swept %v", again, err, swept)
	}
	if e := s.export(t); e.State != export.StateRunning || e.Steps != 2 || len(s.ExportStore.Jobs()) != 1 {
		t.Errorf("export %+v, jobs %v", e, s.ExportStore.Jobs())
	}
}

// A step that died with its server counts as failed, so an export whose
// steps always do ends and leaves nothing.
func TestStepsThatDieWithTheServerEndTheExport(t *testing.T) {
	s := newStepping(t, large(3))
	s.firstStep(t)
	s.blobs.refuse = func(string) bool { panic(errDown) }
	died := func() (died bool) {
		defer func() { died = recover() != nil }()
		_, _ = s.exports.Run(context.Background(), s.id)
		return
	}
	for i := range export.MaxFailures {
		if !died() {
			t.Fatalf("step %d did not run", i)
		}
	}
	if died() {
		t.Fatal("another step ran")
	}
	if e := s.export(t); e.State != export.StateFailed || len(s.blobs.stored) != 0 {
		t.Errorf("left %v of %+v", s.blobs.stored, e)
	}
	if s.Now.IsZero() || s.export(t).FinishedAt.Before(s.Now.Add(-24*time.Hour)) {
		t.Error("ended without its time")
	}
}

// endedStep is a step whose export ends while it writes: the step fails or
// would have saved, and what it then deletes may fail to go too.
type endedStep struct{ stepFails, deleteFails bool }

func (c endedStep) run(t *testing.T, s *stepping) {
	t.Helper()
	ended := false
	s.blobs.refuse = func(key string) bool {
		if !ended && strings.HasSuffix(key, "/000001") {
			ended = true
			s.expire(t)
			s.blobs.keep = func(string) bool { return c.deleteFails }
		}
		return c.stepFails && strings.Contains(key, "/log-")
	}
	if again, err := s.exports.Run(t.Context(), s.id); err == nil || again {
		t.Fatalf("the step of an ended export: %v, %v", again, err)
	}
	if !ended {
		t.Fatal("the export did not end while the step wrote")
	}
	if left := len(s.blobs.stored) > 0; left != c.deleteFails {
		t.Errorf("left %v", s.blobs.stored)
	}
	s.blobs.refuse, s.blobs.keep = nil, nil
}

// A step whose export ends while it writes removes what it stored after
// that, however the step itself ends, and leaves it to the sweep when that
// fails.
func TestAStepOfAnEndedExportLeavesNothing(t *testing.T) {
	for name, c := range map[string]endedStep{
		"it would have saved":    {},
		"it fails":               {stepFails: true},
		"its deletion fails too": {deleteFails: true},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStepping(t, large(3))
			s.firstStep(t)
			c.run(t, s)
			s.expire(t)
			if e := s.export(t); len(s.blobs.stored) != 0 || e.State != export.StateFailed || e.Parts != 0 || e.Steps != 0 {
				t.Errorf("after the sweep %v of %+v", s.blobs.stored, e)
			}
		})
	}
}

// failed fails the export with parts beyond its last saved step.
func (s *stepping) failed(t *testing.T) {
	t.Helper()
	s.firstStep(t)
	s.change(t, func(e *export.Export) { e.Failures = export.MaxFailures - 1 })
	s.blobs.refuse = func(key string) bool { return strings.Contains(key, "/head-") }
	if _, err := s.exports.Run(t.Context(), s.id); !errors.Is(err, errDown) {
		t.Fatal(err)
	}
}

// downloaded writes the export and downloads it; closing the download
// fails with the deletion, which the sweep then finishes.
func (s *stepping) downloaded(t *testing.T) {
	t.Helper()
	for again := true; again; {
		var err error
		if again, err = s.exports.Run(t.Context(), s.id); err != nil {
			t.Fatal(err)
		}
	}
	_, r, err := s.exports.Download(s.clara, s.holdID, s.id, "for counsel")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, r); err != nil {
		t.Fatal(err)
	}
	_ = r.Close()
}

// sweptAfter ends an export whose deletion fails once, after allowed
// objects, and checks that the sweep leaves nothing. It says whether the
// deletion got that far.
func sweptAfter(t *testing.T, allowed int, end func(*stepping, *testing.T)) (stopped bool) {
	t.Helper()
	s := newStepping(t, large(1))
	deleted := 0
	s.blobs.keep = func(string) bool {
		if s.export(t).State == export.StateReady {
			return false // the progress of an export just written
		}
		fail := deleted == allowed
		stopped = stopped || fail
		deleted++
		return fail
	}
	end(s, t)
	s.blobs.refuse, s.blobs.keep = nil, nil
	s.expire(t)
	if len(s.blobs.stored) != 0 {
		t.Errorf("stopped after %d deletions, then the sweep: left %v", allowed, s.blobs.stored)
	}
	return stopped
}

// Wherever the deletion of an export's objects stops, the sweep finds what
// is left of them.
func TestAnInterruptedDeletionIsFinishedByTheSweep(t *testing.T) {
	for name, end := range map[string]func(*stepping, *testing.T){"failed": (*stepping).failed, "downloaded": (*stepping).downloaded} {
		t.Run(name, func(t *testing.T) {
			allowed := 0
			for sweptAfter(t, allowed, end) {
				if allowed++; allowed > 50 {
					t.Fatal("the deletion never ends")
				}
			}
			if allowed < 3 {
				t.Errorf("only %d deletions; the export stored too little to show a gap", allowed)
			}
		})
	}
}
