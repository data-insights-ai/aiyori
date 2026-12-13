// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package imports_test

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"
)

// stepOnce works the queued steps once and returns the run.
func (h *harness) stepOnce(id uuid.UUID) imports.Run {
	h.t.Helper()
	for _, queued := range h.store.TakeQueued() {
		if err := h.steps.Step(h.t.Context(), queued); err != nil {
			h.t.Fatalf("step: %v", err)
		}
	}
	r, err := h.store.Run(h.t.Context(), id)
	if err != nil {
		h.t.Fatal(err)
	}
	return r
}

// A JSONL file larger than a part is copied out of the archive a part a
// step, and the passes then read it from where each step stopped: every
// step works one line, and none inflates the file again.
func TestALargeExportIsCopiedOnceAndReadOnALimitedBudget(t *testing.T) {
	s := imports.DefaultSettings
	s.StepBudget = -1 // every part and every line ends its step
	h := newHarness(t, s)
	pad := `{"type":"role","role":{"name":"x","description":"` + strings.Repeat("x", 3<<20) + `"}}`
	lines := append(append([]string{}, exportLines[:2]...), pad, pad)
	lines = append(lines, exportLines[2:]...)
	archive := exportWithPlan(t, lines)
	r, err := h.service.Upload(h.admin, bytes.NewReader(archive), 0)
	if err != nil {
		t.Fatal(err)
	}
	first := h.stepOnce(r.ID)
	if first.JSONLCopied || first.JSONLSize != 4<<20 || first.LinesDone != 0 {
		t.Fatalf("after the first step: copied %v, %d bytes, %d lines", first.JSONLCopied, first.JSONLSize, first.LinesDone)
	}
	second := h.stepOnce(r.ID)
	if !second.JSONLCopied || second.JSONLSize != int64(len(strings.Join(lines, "\n"))+1) {
		t.Fatalf("after the second step: copied %v, %d bytes", second.JSONLCopied, second.JSONLSize)
	}
	for want := 1; want <= 3; want++ {
		if got := h.stepOnce(r.ID); got.LinesDone != want || got.Offset == 0 {
			t.Fatalf("step %d: %d lines, offset %d", want, got.LinesDone, got.Offset)
		}
	}
	h.work()
	if read, _ := h.service.Run(h.admin, r.ID); read.State != imports.StateReady || read.LinesTotal != len(lines) {
		t.Fatalf("read: %s, %d lines", read.State, read.LinesTotal)
	}
	if _, err := h.service.Start(h.admin, r.ID, "acme", []string{"ci"}); err != nil {
		t.Fatal(err)
	}
	h.work()
	done, _ := h.service.Run(h.admin, r.ID)
	if done.State != imports.StateDone || done.Counts.Messages != 5 || done.JSONLSize != 0 || h.blobs.Len() != 1 {
		t.Errorf("done: %s %+v, JSONL %d, %d blobs", done.State, done.Counts, done.JSONLSize, h.blobs.Len())
	}
}

// crashing is a body that stops the request partway, as a crash of the
// api would.
type crashing struct{ left int }

func (c *crashing) Read(p []byte) (int, error) {
	if c.left == 0 {
		panic("the api stops")
	}
	n := min(len(p), c.left)
	c.left -= n
	return n, nil
}

// One import holds an archive at a time; an upload a crash cut off stays
// recorded as uploading, so deleting its import removes what a store
// kept of it.
func TestOneImportHoldsAnArchiveAndACutUploadIsDeleted(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	func() {
		defer func() { _ = recover() }()
		_, _ = h.service.Upload(h.admin, &crashing{left: 4<<20 + 1}, 0)
	}()
	runs, _, err := h.service.Runs(h.admin, uuid.UUID{}, 10)
	if err != nil || len(runs) != 1 || runs[0].State != imports.StateUploading || runs[0].Archived {
		t.Fatalf("after the crash: %+v, %v", runs, err)
	}
	// What a store may keep of the cut body, at the archive's key.
	if err := h.blobs.Put(t.Context(), "imports/"+runs[0].ID.String()+"/archive", strings.NewReader("PK"), storage.ObjectMeta{}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.Upload(h.admin, bytes.NewReader(exportZip(t)), 0); !errors.Is(err, imports.ErrConflict) {
		t.Errorf("a second archive: %v", err)
	}
	if err := h.service.Delete(h.admin, runs[0].ID); !errors.Is(err, imports.ErrConflict) {
		t.Errorf("an upload still going was deleted: %v", err)
	}
	h.now = h.now.Add(imports.DefaultSettings.StalledAfter + 1)
	if err := h.service.Delete(h.admin, runs[0].ID); err != nil || h.blobs.Len() != 0 {
		t.Fatalf("delete the cut upload: %v, %d blobs", err, h.blobs.Len())
	}
	if _, err := h.service.Upload(h.admin, io.LimitReader(bytes.NewReader(exportZip(t)), 1<<30), 0); err != nil {
		t.Errorf("an upload after it: %v", err)
	}
}

// A step that stopped after it made accounts but before it saved goes on
// from the last checkpoint: it finds the accounts by their ids, which
// name the run, and counts them as made; a bot is made once.
func TestAccountsAStoppedStepMadeAreFoundAgain(t *testing.T) {
	s := imports.DefaultSettings
	s.StepBudget = -1 // every line ends its step
	h := newHarness(t, s)
	bob := uuid.NewV7()
	h.people.byEmail["bob@example.org"], h.people.accounts[bob] = bob, true
	r := h.upload(exportZip(t))
	if _, err := h.service.Start(h.admin, r.ID, "acme", []string{"ci"}); err != nil {
		t.Fatal(err)
	}
	var checkpoint imports.Run
	for got := h.stepOnce(r.ID); got.LinesDone < 10; got = h.stepOnce(r.ID) {
		if got.LinesDone == 6 {
			checkpoint = got
		}
	}
	// The step's records of the people and its saves are lost.
	h.store.ForgetObjects("user")
	if err := h.store.SaveRun(t.Context(), checkpoint); err != nil {
		t.Fatal(err)
	}
	h.work()
	done, _ := h.service.Run(h.admin, r.ID)
	if done.State != imports.StateDone || done.Counts.People != 1 || done.Counts.Matched != 1 || done.Counts.Bots != 1 || h.people.bots != 1 {
		t.Errorf("after going on: %s %+v, %d bots made", done.State, done.Counts, h.people.bots)
	}
}

// An account erased after an import keeps its id taken; a later import
// of the same export makes the person a new one under an id of its own.
func TestAnErasedAccountIsImportedAgainUnderANewID(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	h.run(exportZip(t), "acme", "ci")
	alice := h.people.byEmail["alice@example.org"]
	if err := h.service.EraseMember(t.Context(), alice); err != nil {
		t.Fatal(err)
	}
	h.people.erase(alice)
	again := h.run(exportZip(t), "acme", "ci")
	if again.State != imports.StateDone || again.Counts.People != 1 || h.people.byEmail["alice@example.org"] == alice {
		t.Errorf("the import after her erasure: %s %+v", again.State, again.Counts)
	}
}

// Two posts of an author in one millisecond of a channel, which a webhook
// makes, are told apart by their text, as Mattermost does: both are
// imported, and a second run makes neither again.
func TestASecondPostInTheSameMillisecondIsImported(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	lines := append(append([]string{}, exportLines[:10]...),
		`{"type":"post","post":{"team":"acme","channel":"town-square","user":"alice","message":"one","create_at":1700000900000}}`,
		`{"type":"post","post":{"team":"acme","channel":"town-square","user":"alice","message":"two","create_at":1700000900000}}`)
	archive := zipOf(t, [2]string{"export.jsonl", strings.Join(lines, "\n") + "\n"})
	r := h.run(archive, "acme", "ci")
	if r.Counts.Messages != 2 || slices.ContainsFunc(r.Problems, func(p imports.Problem) bool { return p.Line > 10 }) {
		t.Errorf("counts %+v, problems %v", r.Counts, r.Problems)
	}
	again := h.run(archive, "acme", "ci")
	if again.Counts.Messages != 0 || slices.ContainsFunc(again.Problems, func(p imports.Problem) bool { return p.Line > 10 }) {
		t.Errorf("again: counts %+v, problems %v", again.Counts, again.Problems)
	}
}

// padded is the test export with two lines of 3 MiB, so its JSONL file
// takes two parts.
func padded(t *testing.T) []byte {
	t.Helper()
	pad := `{"type":"role","role":{"name":"x","description":"` + strings.Repeat("x", 3<<20) + `"}}`
	lines := append(append([]string{}, exportLines[:2]...), pad, pad)
	lines = append(lines, exportLines[2:]...)
	return zipOf(t, [2]string{"export.jsonl", strings.Join(lines, "\n") + "\n"})
}

// A step whose skip over what is copied spends its budget would store
// nothing new, and every later one less: the run fails as copyTooSlow.
func TestACopyThatNoLongerGoesOnFails(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	r, err := h.service.Upload(h.admin, bytes.NewReader(padded(t)), 0)
	if err != nil {
		t.Fatal(err)
	}
	h.tick = time.Minute // each reading of the clock is past a step's budget
	if first := h.stepOnce(r.ID); first.JSONLSize != 4<<20 || first.State != imports.StateAnalyzing {
		t.Fatalf("the first step: %s, %d bytes", first.State, first.JSONLSize)
	}
	if second := h.stepOnce(r.ID); second.State != imports.StateFailed || second.Failure != imports.FailureCopyTooSlow || h.blobs.Len() != 0 {
		t.Errorf("the second step: %s %s, %d blobs", second.State, second.Failure, h.blobs.Len())
	}
}

// An inflated JSONL file over MaxJSONL fails before anything is copied.
func TestAJSONLFileOverItsCapFails(t *testing.T) {
	s := imports.DefaultSettings
	s.MaxJSONL = 1 << 20
	h := newHarness(t, s)
	r, err := h.service.Upload(h.admin, bytes.NewReader(padded(t)), 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := h.stepOnce(r.ID); got.Failure != imports.FailureExpandsTooFar || h.blobs.Len() != 0 {
		t.Errorf("the step: %s %s, %d blobs", got.State, got.Failure, h.blobs.Len())
	}
}

// An archive gone between two steps fails its run, which deletes what the
// run kept, instead of being tried again.
func TestAnArchiveThatIsGoneFailsTheRun(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	r, err := h.service.Upload(h.admin, bytes.NewReader(padded(t)), 0)
	if err != nil {
		t.Fatal(err)
	}
	h.tick = time.Minute // each step copies one part
	if first := h.stepOnce(r.ID); first.State != imports.StateAnalyzing || first.JSONLSize == 0 {
		t.Fatalf("the first step: %s, %d bytes", first.State, first.JSONLSize)
	}
	if err := h.blobs.Delete(t.Context(), "imports/"+r.ID.String()+"/archive"); err != nil {
		t.Fatal(err)
	}
	if got := h.stepOnce(r.ID); got.State != imports.StateFailed || got.Failure != imports.FailureArchiveChanged || got.Archived || h.blobs.Len() != 0 {
		t.Errorf("the second step: %s %s, archived %v, %d blobs", got.State, got.Failure, got.Archived, h.blobs.Len())
	}
}
