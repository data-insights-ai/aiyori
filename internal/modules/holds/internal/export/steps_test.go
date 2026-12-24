// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/blobparts"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/holdstest"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
)

var errDown = errors.New("the blob store is down")

// flaky is a blob store that refuses to store some keys and to delete
// some, and knows which it holds.
type flaky struct {
	blobparts.Blobs
	refuse, keep func(key string) bool
	stored       map[string]bool
}

func (f *flaky) Put(ctx context.Context, key string, r io.Reader, meta storage.ObjectMeta) error {
	if f.refuse != nil && f.refuse(key) {
		return errDown
	}
	f.stored[key] = true
	return f.Blobs.Put(ctx, key, r, meta)
}

func (f *flaky) Delete(ctx context.Context, key string) error {
	if f.keep != nil && f.keep(key) {
		return errDown
	}
	delete(f.stored, key)
	return f.Blobs.Delete(ctx, key)
}

// stepping is the export part whose every step writes one part only, as
// its clock moves an hour whenever it is read, on a blob store that fails
// as told, and an export asked for.
type stepping struct {
	*holdstest.Harness
	exports *export.Service
	blobs   *flaky
	clara   context.Context
	holdID  uuid.UUID
	id      uuid.UUID
}

func newStepping(t *testing.T, src export.Source) *stepping {
	t.Helper()
	h := holdstest.NewHarness(t)
	clara, _ := h.Compliance()
	_, ada := h.Person(identity.RoleMember, "Ada")
	s := &stepping{Harness: h, blobs: &flaky{Blobs: h.Blobs, stored: map[string]bool{}}, clara: clara}
	if src == nil {
		src = export.Sources{Chats: h.Records, Accounts: h.People, Members: h.Members}
	}
	s.exports = export.NewService(export.Ports{
		Store: h.ExportStore, Blobs: s.blobs, Signer: h.Signer, Recipients: h.People, Audit: h.Audit, Source: src,
		Now: func() time.Time { h.Now = h.Now.Add(time.Hour); return h.Now },
	})
	hold, err := h.Holds.Create(clara, holds.Definition{Matter: "m", Custodians: []uuid.UUID{ada}}, "r")
	if err != nil {
		t.Fatal(err)
	}
	e, err := s.exports.Request(clara, hold.ID, "for counsel")
	if err != nil {
		t.Fatal(err)
	}
	s.holdID, s.id = hold.ID, e.ID
	return s
}

func (s *stepping) export(t *testing.T) export.Export {
	t.Helper()
	e, err := s.ExportStore.Export(t.Context(), s.id)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// large is a conversation of messages whose files fill a part each, the
// first with more bytes than one part of the blob store.
func large(messages int) source {
	s, _ := newSource()
	s.messages = nil
	noise := make([]byte, blobparts.Size+blobparts.Size/2)
	random := rand.NewChaCha8([32]byte{1})
	_, _ = random.Read(noise)
	for i := range messages {
		file := chat.Attachment{ID: uuid.NewV7(), Name: "scan.tif", Size: 300 << 20}
		s.files[file.ID] = "scan"
		if i == 0 {
			s.files[file.ID] = string(noise)
		}
		s.messages = append(s.messages, records.HeldMessage{
			ID: uuid.NewV7(), AuthorID: s.people[0].ID, CreatedAt: at.Add(time.Duration(i) * time.Minute),
			Versions: []chat.Version{{Number: 1, Markdown: "scan", CreatedAt: at}}, Attachments: []chat.Attachment{file},
		})
	}
	return s
}

// interruptedStep runs a step that dies twice first, once with parts
// written and nothing saved, once with the api that stops, and says
// whether there is another; the last step saves nothing it could die at.
func (s *stepping) interruptedStep(t *testing.T) bool {
	t.Helper()
	s.blobs.refuse = func(key string) bool { return strings.Contains(key, "/head-") }
	if _, err := s.exports.Run(t.Context(), s.id); err == nil {
		return false
	} else if !errors.Is(err, errDown) {
		t.Fatal(err)
	}
	s.blobs.refuse = nil
	stopped, stop := context.WithCancel(t.Context())
	stop()
	if _, err := s.exports.Run(stopped, s.id); err == nil {
		t.Fatal("a stopped step reported success")
	}
	if n := s.export(t).Failures; n != 1 {
		t.Fatalf("%d failures counted, want the store's only", n)
	}
	again, err := s.exports.Run(t.Context(), s.id)
	if err != nil {
		t.Fatal(err)
	}
	return again
}

func (s *stepping) download(t *testing.T) []byte {
	t.Helper()
	_, r, err := s.exports.Download(s.clara, s.holdID, s.id, "for counsel")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	return body
}

// messageIDs are the messages the export holds, in its order.
func messageIDs(t *testing.T, zr *zip.Reader) []uuid.UUID {
	t.Helper()
	var out []uuid.UUID
	for _, f := range zr.File {
		if !strings.Contains(f.Name, "/messages-") {
			continue
		}
		for _, line := range readLines(t, zr, f.Name) {
			var m export.Message
			if err := json.Unmarshal(line, &m); err != nil {
				t.Fatal(err)
			}
			out = append(out, m.ID)
		}
	}
	return out
}

// An export larger than one step goes on where the last saved step ended,
// also after steps that died before they were saved (a deploy), and is
// one verified file of every message, once.
func TestAnExportInStepsSurvivesInterruptions(t *testing.T) {
	src := large(5)
	s := newStepping(t, src)
	steps := 1
	for s.interruptedStep(t) {
		steps++
	}
	if steps < 5 {
		t.Errorf("written in %d steps, want one per part at least", steps)
	}
	done := s.export(t)
	if done.State != export.StateReady || done.Summary != (export.Summary{Messages: 5, Files: 5, Conversations: 1}) {
		t.Fatalf("export %+v", done)
	}
	if len(s.blobs.stored) != done.Parts {
		t.Errorf("the steps' progress stayed: %v", s.blobs.stored)
	}
	body := s.download(t)
	if _, err := export.Verify(bytes.NewReader(body), int64(len(body)), s.Signer.Public()); err != nil {
		t.Fatal(err)
	}
	zr := mustZip(t, body)
	want := make([]uuid.UUID, len(src.messages))
	for i, m := range src.messages {
		want[i] = m.ID
	}
	if got := messageIDs(t, zr); !slices.Equal(got, want) {
		t.Errorf("messages %v, want %v", got, want)
	}
	if people := readFile(t, zr, "people.jsonl"); strings.Count(people, "\n") != 3 {
		t.Errorf("people %s", people)
	}
	if left := s.blobs.stored; len(left) != 0 {
		t.Errorf("after the download: %v", left)
	}
}

// What a module keeps with cursors is split into parts, and an export that
// is interrupted between them has each line once.
func TestAModulesLinesAreExportedInParts(t *testing.T) {
	src := large(1)
	items := make([]module.HeldItem, export.EventsPerFile+1)
	for i := range items {
		items[i] = module.HeldItem{Value: i, Cursor: strconv.Itoa(i)}
	}
	src.kept = []export.KeptFile{{Name: "documents.jsonl", Items: lines(items...)}, {Name: "record.jsonl", Items: lines(module.HeldItem{Value: 0})}}
	s := newStepping(t, src)
	for s.interruptedStep(t) {
	}
	if done := s.export(t); done.State != export.StateReady || done.Summary.Conversations != 1 {
		t.Fatalf("export %+v", done)
	}
	zr, dir := mustZip(t, s.download(t)), "conversations/"+src.channel.ID.String()
	first, second := readLines(t, zr, dir+"/documents-00000.jsonl"), readLines(t, zr, dir+"/documents-00001.jsonl")
	if len(first) != export.EventsPerFile || len(second) != 1 || string(second[0]) != strconv.Itoa(export.EventsPerFile) {
		t.Errorf("%d lines, then %s", len(first), second)
	}
	if got := readLines(t, zr, dir+"/record.jsonl"); len(got) != 1 {
		t.Errorf("record %s", got)
	}
}

// An export fails only once its steps failed MaxFailures times in a row,
// and leaves nothing behind.
func TestAnExportFailsAfterRepeatedFailures(t *testing.T) {
	s := newStepping(t, large(2))
	if again, err := s.exports.Run(t.Context(), s.id); err != nil || !again {
		t.Fatalf("the first step: %v, %v", again, err)
	}
	s.blobs.refuse = func(string) bool { return true }
	for range export.MaxFailures {
		if e := s.export(t); e.State != export.StateRunning {
			t.Fatalf("failed early: %+v", e)
		}
		if _, err := s.exports.Run(t.Context(), s.id); !errors.Is(err, errDown) {
			t.Fatal(err)
		}
	}
	if e := s.export(t); e.State != export.StateFailed || e.Failure != "write" || e.Parts != 0 || e.Steps != 0 {
		t.Errorf("export %+v", e)
	}
	if left := s.blobs.stored; len(left) != 0 {
		t.Errorf("left %v", left)
	}
	if again, err := s.exports.Run(t.Context(), s.id); err != nil || again {
		t.Errorf("a failed export ran again: %v, %v", again, err)
	}
}

// The sweep queues an export again whose job ended before it, once it
// saved no step for StalledAfter, and no other.
func TestTheSweepResumesAStalledExport(t *testing.T) {
	s := newStepping(t, large(2))
	if again, err := s.exports.Run(t.Context(), s.id); err != nil || !again {
		t.Fatalf("the first step: %v, %v", again, err)
	}
	saved := s.export(t).ProgressedAt
	for _, c := range []struct {
		after time.Duration
		jobs  int
	}{{export.StalledAfter - time.Second, 1}, {export.StalledAfter + time.Second, 2}} {
		if err := s.exports.Resume(t.Context(), saved.Add(c.after)); err != nil {
			t.Fatal(err)
		}
		if got := s.ExportStore.Jobs(); len(got) != c.jobs || got[len(got)-1] != s.id {
			t.Errorf("%v after its last step the jobs are %v, want %d", c.after, got, c.jobs)
		}
	}
}
