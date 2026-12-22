// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export_test

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/holdstest"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
)

// The export of a hold, written by its job, holds every held message and
// file, verifies against its signed manifest and is downloaded once.
func TestAHoldsExportIsWrittenVerifiedAndDownloadedOnce(t *testing.T) {
	h := holdstest.NewHarness(t)
	clara, _ := h.Compliance()
	ada, adaID := h.Person(identity.RoleMember, "Ada")
	room := h.Channel(ada, "room", chat.KindPublic)
	file := h.Upload(ada, room.ID, "terms.txt", "the terms")
	if _, err := h.Messages.Post(ada, room.ID, chat.NewMessage{Markdown: "see the terms", AttachmentIDs: []uuid.UUID{file.ID}}); err != nil {
		t.Fatal(err)
	}
	gone := h.Post(ada, room.ID, "deleted")
	hold, err := h.Holds.Create(clara, holds.Definition{Matter: "m", Custodians: []uuid.UUID{adaID}}, "r")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Messages.Delete(ada, gone.ID); err != nil {
		t.Fatal(err)
	}
	e, err := h.Exports.Request(clara, hold.ID, "for counsel")
	if err != nil || e.State != export.StateQueued || !slices.Equal(h.ExportStore.Jobs(), []uuid.UUID{e.ID}) {
		t.Fatalf("request %+v, %v, jobs %v", e, err, h.ExportStore.Jobs())
	}
	if _, _, err := h.Exports.Download(clara, hold.ID, e.ID, "too early"); !errors.Is(err, export.ErrNotReady) {
		t.Errorf("a queued export downloaded: %v", err)
	}
	if _, err := h.Exports.Run(t.Context(), e.ID); err != nil {
		t.Fatal(err)
	}
	body := download(t, h, hold.ID, e.ID)
	m, err := export.Verify(bytes.NewReader(body), int64(len(body)), h.Signer.Public())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(m.Files, func(f export.File) bool { return f.Path == "files/"+file.ID.String()+"/terms.txt" }) {
		t.Errorf("the file is not in %+v", m.Files)
	}
	done, _ := h.Exports.Export(clara, hold.ID, e.ID)
	if done.State != export.StateDownloaded || done.Summary.Messages != 2 || done.Summary.Files != 1 || done.Parts != 0 {
		t.Errorf("export %+v", done)
	}
	if _, _, err := h.Exports.Download(clara, hold.ID, e.ID, "again"); !errors.Is(err, export.ErrGone) {
		t.Errorf("a second download: %v", err)
	}
	if got := h.Audit.Actions(); !containsAll(got, audit.HoldExportRequested, audit.HoldExportFinished, audit.HoldExportDownloaded) {
		t.Errorf("audited %v", got)
	}
}

func download(t *testing.T, h *holdstest.Harness, holdID, id uuid.UUID) []byte {
	t.Helper()
	clara, _ := h.Compliance()
	_, body, err := h.Exports.Download(clara, holdID, id, "for counsel")
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	if err := body.Close(); err != nil {
		t.Fatal(err)
	}
	return b
}

func containsAll(got []audit.Action, want ...audit.Action) bool {
	for _, w := range want {
		if !slices.Contains(got, w) {
			return false
		}
	}
	return true
}

// A ready export nobody downloads goes after export.Keep with its file,
// and one whose job died fails then.
func TestAnExportNobodyDownloadsExpires(t *testing.T) {
	h := holdstest.NewHarness(t)
	clara, _ := h.Compliance()
	_, ada := h.Person(identity.RoleMember, "Ada")
	hold, err := h.Holds.Create(clara, holds.Definition{Matter: "m", Custodians: []uuid.UUID{ada}}, "r")
	if err != nil {
		t.Fatal(err)
	}
	ready, _ := h.Exports.Request(clara, hold.ID, "r")
	if _, err := h.Exports.Run(t.Context(), ready.ID); err != nil {
		t.Fatal(err)
	}
	died, _ := h.Exports.Request(clara, hold.ID, "r")
	if n, err := h.Exports.Expire(t.Context(), h.Now.Add(export.Keep+time.Minute)); err != nil || n != 2 {
		t.Fatalf("expired %d, %v", n, err)
	}
	for id, want := range map[uuid.UUID]export.State{ready.ID: export.StateExpired, died.ID: export.StateFailed} {
		if e, _ := h.Exports.Export(clara, hold.ID, id); e.State != want || e.Parts != 0 {
			t.Errorf("export %+v, want %s", e, want)
		}
	}
	if _, _, err := h.Blobs.Get(t.Context(), "holds/exports/"+ready.ID.String()+"/000000"); err == nil {
		t.Error("an expired export kept its file")
	}
}

// The key that verifies exports is the signer's, for a compliance
// account.
func TestTheExportKeyIsTheSigners(t *testing.T) {
	h := holdstest.NewHarness(t)
	clara, _ := h.Compliance()
	k, err := h.Exports.Key(clara)
	if err != nil || k.ID != h.Signer.KeyID() || k.Algorithm != export.Algorithm || k.PEM != h.Signer.PEM() {
		t.Errorf("key %+v, %v", k, err)
	}
}
