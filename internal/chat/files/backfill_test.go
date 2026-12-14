// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package files_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Files stored before scanning was on are checked afterwards, newest
// first, but only once no new upload waits; they stay available meanwhile.
func TestStoredFilesAreCheckedAfterTheNewUploads(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	older := h.upload(ada, c.ID, "older.txt", "older")
	h.Now = h.Now.Add(time.Minute)
	old := h.upload(ada, c.ID, "old.txt", "old")
	sc := scanning(h)
	fresh := h.upload(ada, c.ID, "new.txt", "new")
	if _, body, err := h.service.Download(ada, old.ID); err != nil || read(t, body) != "old" {
		t.Errorf("a stored file while it waits: %v", err)
	}
	h.drain()
	if len(sc.got) != 1 || sc.got[0] != "new" {
		t.Fatalf("the first round sent %v", sc.got)
	}
	h.drain()
	if len(sc.got) != 3 || sc.got[1] != "old" || sc.got[2] != "older" {
		t.Errorf("then %v", sc.got)
	}
	for _, id := range []uuid.UUID{fresh.ID, old.ID, older.ID} {
		if got := h.attachment(id); got.State != chat.AttachmentReady || got.Scan != chat.ScanClean {
			t.Errorf("%s: %+v", got.Name, got)
		}
	}
	waiting, err := h.service.BackfillWaiting(ada)
	if err != nil || waiting != 0 {
		t.Errorf("waiting %d, %v", waiting, err)
	}
}

// The scanner's pace bounds the check of stored files: one file each time
// it lets one through.
func TestTheCheckOfStoredFilesKeepsThePace(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		h.upload(ada, c.ID, name, name)
	}
	sc := scanning(h)
	sc.set(func(s *scanner) { s.paced = 1 })
	h.drain()
	h.drain()
	if len(sc.got) != 1 {
		t.Fatalf("with one let through: %v", sc.got)
	}
	sc.set(func(s *scanner) { s.paced = 1 })
	h.drain()
	if len(sc.got) != 2 {
		t.Errorf("with the next let through: %v", sc.got)
	}
	waiting, err := h.service.BackfillWaiting(ada)
	if err != nil || waiting != 1 {
		t.Errorf("waiting %d, %v", waiting, err)
	}
}

// A stored file with malware is blocked as a new upload is; the admins
// hear how many, as its uploader may be long gone.
func TestAThreatInAStoredFileBlocksIt(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	_, adminID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	old := h.upload(ada, c.ID, "eicar.com", "X5O!P%@AP")
	sc := scanning(h)
	sc.verdict, sc.admins = files.Verdict{Infected: true, Threat: "Eicar-Test-Signature"}, []uuid.UUID{adminID}
	h.Store.Events()
	h.drain()
	if got := h.attachment(old.ID); got.State != chat.AttachmentBlocked || got.Scan != chat.ScanInfected || got.Threat != "Eicar-Test-Signature" {
		t.Fatalf("after the check %+v", got)
	}
	if _, _, err := h.service.Download(ada, old.ID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a blocked file downloaded: %v", err)
	}
	// The file's readers hear of it, and the admin of the progress.
	if events := h.Store.Events(); len(events) != 2 || events[0].Type != chat.AttachmentScanned || events[0].AttachmentID != old.ID {
		t.Errorf("events %+v", events)
	}
	notices := h.Store.Notices()
	req, ok := notices[len(notices)-1].(notify.Request)
	if !ok || len(req.Recipients) != 1 || req.Recipients[0].UserID != adminID || req.Recipients[0].Source != files.SourceStoredFilesBlocked ||
		req.Line["en"] != "Stored files the malware scanner blocked: 1" || req.Link != "/admin/scanning" {
		t.Errorf("notice %+v", notices)
	}
	entry := h.Audit.Last(t)
	if entry.Action != audit.AttachmentBlocked || entry.Details["stored"] != "true" || entry.Details["threat"] != "Eicar-Test-Signature" {
		t.Errorf("audit %+v", entry)
	}
}

// A check an api left unfinished (a restart, a rollback) resumes once its
// lease ran out, and a file once checked is not checked again.
func TestTheCheckOfStoredFilesResumesWhereItLeftOff(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	old := h.upload(ada, c.ID, "old.txt", "old")
	sc := scanning(h)
	if _, ok, err := h.Store.ClaimAttachmentBackfill(t.Context(), h.Now, h.Now.Add(3*time.Minute)); err != nil || !ok {
		t.Fatalf("the api that stopped: %v, %v", ok, err)
	}
	h.drain()
	if len(sc.got) != 0 {
		t.Fatalf("checked under another api's lease: %v", sc.got)
	}
	h.Now = h.Now.Add(4 * time.Minute)
	h.drain()
	h.drain()
	if len(sc.got) != 1 || h.attachment(old.ID).Scan != chat.ScanClean {
		t.Errorf("after the lease: %v, %+v", sc.got, h.attachment(old.ID))
	}
}

// A scanner that cannot check a stored file leaves it available and tries
// again later.
func TestAStoredFileWaitsOutAScannerThatIsDown(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	old := h.upload(ada, c.ID, "old.txt", "old")
	sc := scanning(h)
	sc.err = errors.New("connection refused")
	h.drain()
	h.drain()
	if got := h.attachment(old.ID); got.State != chat.AttachmentReady || got.Scan != chat.ScanNone || len(sc.got) != 1 {
		t.Errorf("after a failure %+v, %d tries", got, len(sc.got))
	}
	sc.set(func(s *scanner) { s.err = nil })
	h.Now = h.Now.Add(2 * time.Minute)
	h.drain()
	if got := h.attachment(old.ID); got.Scan != chat.ScanClean {
		t.Errorf("once the scanner is back %+v", got)
	}
}

// The admins' open pages hear that the count of stored files still to
// check changed at most every 10 seconds, by the clock, and once none is
// left, also when the pace ended the round before; nobody else hears it.
func TestTheAdminsSeeTheProgressLive(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	_, adminID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	for _, name := range []string{"a.txt", "b.txt", "c.txt", "d.txt"} {
		h.upload(ada, c.ID, name, name)
	}
	sc := scanning(h)
	sc.set(func(s *scanner) { s.admins = []uuid.UUID{adminID} })
	h.Store.Events()
	progress := func() []chat.Event {
		var out []chat.Event
		for _, e := range h.Store.Events() {
			if e.Type == "scanning.changed" {
				out = append(out, e)
			}
		}
		return out
	}
	round := func(paced int) {
		sc.set(func(s *scanner) { s.paced = paced })
		h.drain()
	}
	round(1)
	if got := progress(); len(got) != 1 || got[0].Topic != chat.UserTopic(adminID) {
		t.Fatalf("the first round %+v", got)
	}
	round(1)
	if got := progress(); len(got) != 0 {
		t.Errorf("within 10 seconds %+v", got)
	}
	h.Now = h.Now.Add(10 * time.Second)
	round(1)
	if got := progress(); len(got) != 1 {
		t.Errorf("10 seconds later %+v", got)
	}
	round(1) // the last file; the pace stops the round before it finds none
	if got := progress(); len(got) != 0 {
		t.Errorf("the last file within 10 seconds %+v", got)
	}
	round(-1)
	if got := progress(); len(got) != 1 {
		t.Errorf("once none is left %+v", got)
	}
	round(-1)
	if got := progress(); len(got) != 0 {
		t.Errorf("an idle round %+v", got)
	}
}
