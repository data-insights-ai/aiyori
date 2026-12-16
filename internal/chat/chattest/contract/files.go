// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
)

// filesCases are what a files.Store holds of uploads, attached files and
// the purge queue.
var filesCases = cases{
	{"an upload is stored, made ready and attached once", uploads},
	{"a message's files are listed oldest upload first, without deleted ones", messageFiles},
	{"a channel's files are listed by kind, name and order", channelFiles},
	{"a free upload is kept, released and marked stale", staleUploads},
	{"the purge takes deleted files in the order deleted", purgeQueue},
	{"the scan queue leases pending files, keeps a lease and records outcomes", scanQueue},
	{"the backfill queue leases stored files without a scan, newest first", backfillQueue},
}

// upload stores a ready upload of uploader in the channel at minute.
func upload(t *testing.T, s Store, channelID, uploader uuid.UUID, name, contentType string, size int64, minute int) chat.Attachment {
	t.Helper()
	a := chat.Attachment{
		ID: uuid.NewV7(), ChannelID: channelID, UploaderID: uploader, Name: name, ContentType: contentType, Size: size,
		State: chat.AttachmentReady, CreatedAt: at(minute),
	}
	if err := s.InsertAttachment(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	return a
}

// attach attaches the upload to the message.
func attach(t *testing.T, s Store, a chat.Attachment, messageID uuid.UUID) {
	t.Helper()
	if err := s.AttachToMessage(t.Context(), a.ID, messageID); err != nil {
		t.Fatal(err)
	}
}

func uploads(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	a := chat.Attachment{
		ID: uuid.NewV7(), ChannelID: c.ID, UploaderID: ada, Name: "plan.pdf", ContentType: "application/pdf",
		State: chat.AttachmentScanning, CreatedAt: at(2),
	}
	if err := s.InsertAttachment(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkAttachmentReady(ctx, a.ID, 1234, chat.AttachmentReady, chat.ScanTooLarge, at(2)); err != nil {
		t.Fatal(err)
	}
	got := must(s.AttachmentByID(ctx, a.ID))(t)
	if got.Size != 1234 || got.State != chat.AttachmentReady || got.Scan != chat.ScanTooLarge || got.Name != "plan.pdf" ||
		got.MessageID != (uuid.UUID{}) || !got.CreatedAt.Equal(at(2)) {
		t.Errorf("ready: %+v", got)
	}
	if _, err := s.AttachmentByID(ctx, uuid.NewV7()); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an unknown upload: %v", err)
	}
	m := post(t, s, c.ID, ada, uuid.UUID{}, 3)
	err := s.InTx(ctx, func(ctx context.Context, tx chat.Store) error {
		if locked, err := tx.AttachmentForUpdate(ctx, a.ID); err != nil || locked.ID != a.ID {
			t.Errorf("for update: %+v, %v", locked, err)
		}
		return tx.AttachToMessage(ctx, a.ID, m.ID)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AttachToMessage(ctx, a.ID, post(t, s, c.ID, ada, uuid.UUID{}, 4).ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("attached twice: %v", err)
	}
	deleted := upload(t, s, c.ID, ada, "old.txt", "text/plain", 1, 5)
	if err := s.MarkAttachmentDeleted(ctx, deleted.ID, at(6)); err != nil {
		t.Fatal(err)
	}
	if err := s.AttachToMessage(ctx, deleted.ID, m.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a deleted upload attached: %v", err)
	}
	if err := s.MarkAttachmentReady(ctx, deleted.ID, 2, chat.AttachmentReady, chat.ScanNone, at(6)); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a deleted upload made ready: %v", err)
	}
}

func messageFiles(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	other := channel(t, s, chat.KindPublic, "other", ada, 1)
	m, n, elsewhere := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, other.ID, ada, uuid.UUID{}, 2)
	first, second := upload(t, s, c.ID, ada, "a.png", "image/png", 1, 3), upload(t, s, c.ID, ada, "b.png", "image/png", 1, 4)
	gone, third := upload(t, s, c.ID, ada, "c.png", "image/png", 1, 5), upload(t, s, c.ID, ada, "d.png", "image/png", 1, 6)
	outside := upload(t, s, other.ID, ada, "e.png", "image/png", 1, 6)
	attach(t, s, second, m.ID)
	attach(t, s, first, m.ID)
	attach(t, s, gone, m.ID)
	attach(t, s, third, n.ID)
	attach(t, s, outside, elsewhere.ID)
	if err := s.MarkAttachmentDeleted(ctx, gone.ID, at(7)); err != nil {
		t.Fatal(err)
	}
	got := must(s.AttachmentsOfMessages(ctx, c.ID, []uuid.UUID{m.ID, n.ID, elsewhere.ID}))(t)
	if len(got) != 2 || !slices.Equal(attachmentIDs(got[m.ID]), []uuid.UUID{first.ID, second.ID}) ||
		!slices.Equal(attachmentIDs(got[n.ID]), []uuid.UUID{third.ID}) {
		t.Errorf("the channel's message files: %v", got)
	}
	if err := s.MarkMessageAttachmentsDeleted(ctx, m.ID, at(8)); err != nil {
		t.Fatal(err)
	}
	if got := must(s.AttachmentsOfMessages(ctx, c.ID, []uuid.UUID{m.ID, n.ID}))(t); len(got) != 1 || len(got[n.ID]) != 1 {
		t.Errorf("after deleting the message's files: %v", got)
	}
	if a := must(s.AttachmentByID(ctx, gone.ID))(t); a.DeletedAt == nil || !a.DeletedAt.Equal(at(7)) {
		t.Errorf("a deleted file keeps when it was deleted: %+v", a)
	}
}

func channelFiles(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	m, gone := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 2)
	photo := upload(t, s, c.ID, ada, "photo.png", "image/png", 300, 3)
	plan := upload(t, s, c.ID, ada, "plan.pdf", "application/pdf", 100, 4)
	song := upload(t, s, c.ID, ada, "song.mp3", "audio/mpeg", 200, 5)
	hidden := upload(t, s, c.ID, ada, "zip.zip", "application/zip", 50, 6)
	upload(t, s, c.ID, ada, "free.png", "image/png", 10, 7)
	for _, a := range []chat.Attachment{photo, plan, song} {
		attach(t, s, a, m.ID)
	}
	attach(t, s, hidden, gone.ID)
	if err := s.MarkDeleted(ctx, gone.ID, at(8)); err != nil {
		t.Fatal(err)
	}
	list := func(l files.FileListing) []uuid.UUID {
		t.Helper()
		l.Limit = 10
		return attachmentIDs(must(s.FilesOfChannel(ctx, c.ID, l))(t))
	}
	for _, c := range []struct {
		l    files.FileListing
		want []uuid.UUID
	}{
		{files.FileListing{Sort: files.SortNewest}, []uuid.UUID{song.ID, plan.ID, photo.ID}},
		{files.FileListing{Sort: files.SortByName}, []uuid.UUID{photo.ID, plan.ID, song.ID}},
		{files.FileListing{Sort: files.SortBySize}, []uuid.UUID{photo.ID, song.ID, plan.ID}},
		{files.FileListing{Sort: files.SortByName, Kind: files.FileDocument}, []uuid.UUID{plan.ID}},
		{files.FileListing{Sort: files.SortByName, Kind: files.FileAudio}, []uuid.UUID{song.ID}},
		{files.FileListing{Sort: files.SortByName, Text: "pl"}, []uuid.UUID{plan.ID}},
		{files.FileListing{Sort: files.SortByName, After: &files.FileKey{Name: "photo.png", ID: photo.ID}}, []uuid.UUID{plan.ID, song.ID}},
		{files.FileListing{Sort: files.SortBySize, After: &files.FileKey{Size: 300, ID: photo.ID}}, []uuid.UUID{song.ID, plan.ID}},
		{files.FileListing{Sort: files.SortNewest, After: &files.FileKey{ID: song.ID}}, []uuid.UUID{plan.ID, photo.ID}},
	} {
		if got := list(c.l); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.l, got, c.want)
		}
	}
	readBoundFiles(t, s)
}

// readBoundFiles: an invocation's bounds keep only the files of messages
// its grant reads, in the query, for each kind of bound.
func readBoundFiles(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPrivate, "bounded", ada, 1)
	root, alone := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 2)
	reply, late := post(t, s, c.ID, ada, root.ID, 3), post(t, s, c.ID, ada, root.ID, 3)
	of := map[uuid.UUID]uuid.UUID{}
	for i, m := range []chat.Message{root, alone, reply, late} {
		f := upload(t, s, c.ID, ada, string(rune('a'+i))+".txt", "text/plain", 1, 4)
		attach(t, s, f, m.ID)
		of[m.ID] = f.ID
	}
	filesOf := func(ids ...uuid.UUID) []uuid.UUID {
		out := make([]uuid.UUID, len(ids))
		for i, id := range ids {
			out[i] = of[id]
		}
		return out
	}
	for name, c2 := range map[string]struct {
		b    chat.ReadBounds
		want []uuid.UUID
	}{
		"none":           {chat.ReadBounds{}, nil},
		"one message":    {chat.ReadBounds{Messages: []uuid.UUID{alone.ID}}, filesOf(alone.ID)},
		"up to a reply":  {chat.ReadBounds{UpTo: reply.ID}, filesOf(root.ID, alone.ID, reply.ID)},
		"a thread to it": {chat.ReadBounds{Threads: []chat.ThreadBound{{Root: root.ID, UpTo: reply.ID}}}, filesOf(root.ID, reply.ID)},
	} {
		got := attachmentIDs(must(s.FilesOfChannel(ctx, c.ID, files.FileListing{Sort: files.SortByName, Limit: 10, Within: &c2.b}))(t))
		if !slices.Equal(got, c2.want) {
			t.Errorf("%s: %v, want %v", name, got, c2.want)
		}
	}
}

func staleUploads(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	plain := func(name string) chat.Attachment { return upload(t, s, c.ID, ada, name, "text/plain", 1, 2) }
	stale, kept, released, attached := plain("a"), plain("b"), plain("c"), plain("d")
	fresh := upload(t, s, c.ID, ada, "e", "text/plain", 1, 20)
	attach(t, s, attached, post(t, s, c.ID, ada, uuid.UUID{}, 3).ID)
	for _, id := range []uuid.UUID{kept.ID, released.ID} {
		if err := s.KeepUpload(ctx, id, at(30)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.KeepUpload(ctx, attached.ID, at(30)); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an attached upload kept: %v", err)
	}
	if err := s.ReleaseUpload(ctx, kept.ID, bob); err != nil {
		t.Errorf("another's upload released: %v", err)
	}
	if err := s.ReleaseUpload(ctx, released.ID, ada); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkStaleUploadsDeleted(ctx, at(10), at(11)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		a       chat.Attachment
		deleted bool
	}{{stale, true}, {kept, false}, {released, true}, {attached, false}, {fresh, false}} {
		got := must(s.AttachmentByID(ctx, c.a.ID))(t)
		if (got.DeletedAt != nil) != c.deleted || c.deleted && !got.DeletedAt.Equal(at(11)) {
			t.Errorf("%s: deleted at %v, want deleted %v", c.a.Name, got.DeletedAt, c.deleted)
		}
	}
	if got := must(s.AttachmentByID(ctx, kept.ID))(t); got.KeptUntil == nil || !got.KeptUntil.Equal(at(30)) {
		t.Errorf("kept until: %v", got.KeptUntil)
	}
}

func purgeQueue(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	plain := func(name string) chat.Attachment { return upload(t, s, c.ID, ada, name, "text/plain", 1, 2) }
	first, second, live := plain("a"), plain("b"), plain("c")
	for i, a := range []chat.Attachment{second, first} {
		if err := s.MarkAttachmentDeleted(ctx, a.ID, at(3+i)); err != nil {
			t.Fatal(err)
		}
	}
	if got := attachmentIDs(must(s.DeletedAttachments(ctx, 10))(t)); !slices.Equal(got, []uuid.UUID{second.ID, first.ID}) {
		t.Errorf("the purge queue: %v", got)
	}
	if err := s.RequeueDeletedAttachment(ctx, second.ID, at(9)); err != nil {
		t.Fatal(err)
	}
	if got := attachmentIDs(must(s.DeletedAttachments(ctx, 1))(t)); !slices.Equal(got, []uuid.UUID{first.ID}) {
		t.Errorf("after requeueing the first one: %v", got)
	}
	if err := s.DeleteAttachment(ctx, live.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AttachmentByID(ctx, live.ID); err != nil {
		t.Errorf("a live file is not removed: %v", err)
	}
	if err := s.DeleteAttachment(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AttachmentByID(ctx, first.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a removed file: %v", err)
	}
}

func attachmentIDs(as []chat.Attachment) []uuid.UUID {
	out := make([]uuid.UUID, len(as))
	for i, a := range as {
		out[i] = a.ID
	}
	return out
}

// pending stores an upload of uploader waiting for the scanner, due at
// minute.
func pending(t *testing.T, s Store, channelID, uploader uuid.UUID, minute int) chat.Attachment {
	t.Helper()
	a := chat.Attachment{
		ID: uuid.NewV7(), ChannelID: channelID, UploaderID: uploader, Name: "f.bin", ContentType: "application/octet-stream",
		State: chat.AttachmentScanning, CreatedAt: at(minute),
	}
	if err := s.InsertAttachment(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkAttachmentReady(t.Context(), a.ID, 10, chat.AttachmentScanning, chat.ScanPending, at(minute)); err != nil {
		t.Fatal(err)
	}
	return a
}

func scanQueue(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	older, newer := pending(t, s, c.ID, ada, 2), pending(t, s, c.ID, ada, 3)
	upload(t, s, c.ID, ada, "ready.txt", "text/plain", 1, 1)
	if _, ok, err := s.ClaimAttachmentScan(ctx, at(1), at(10)); err != nil || ok {
		t.Fatalf("a claim before any is due: %v, %v", ok, err)
	}
	first, ok, err := s.ClaimAttachmentScan(ctx, at(4), at(10))
	if err != nil || !ok || first.ID != older.ID || first.ScanAttempts != 1 || first.Scan != chat.ScanPending {
		t.Fatalf("first claim: %+v, %v, %v", first, ok, err)
	}
	second, ok, err := s.ClaimAttachmentScan(ctx, at(4), at(11))
	if err != nil || !ok || second.ID != newer.ID {
		t.Fatalf("second claim: %+v, %v, %v", second, ok, err)
	}
	if _, ok, err := s.ClaimAttachmentScan(ctx, at(4), at(12)); err != nil || ok {
		t.Errorf("a leased file claimed again: %v, %v", ok, err)
	}
	backlog(t, s, at(20), 2, at(2))
	scanOutcomes(t, s, older, newer)
}

// backlog checks how many files wait at now and since when.
func backlog(t *testing.T, s Store, now time.Time, want int, since time.Time) {
	t.Helper()
	waiting, oldest, err := s.AttachmentScanBacklog(t.Context(), now)
	if err != nil || waiting != want || !oldest.Equal(since) {
		t.Errorf("backlog: %d, %v, %v", waiting, oldest, err)
	}
}

// scanOutcomes finishes the scans of older and newer, leased until
// minutes 10 and 11.
func scanOutcomes(t *testing.T, s Store, older, newer chat.Attachment) {
	ctx := t.Context()
	stale := files.ScanFinish{ID: older.ID, Lease: at(9), State: chat.AttachmentReady, Scan: chat.ScanClean}
	if _, err := s.FinishAttachmentScan(ctx, stale); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("finished under a lost lease: %v", err)
	}
	blocked := files.ScanFinish{ID: older.ID, Lease: at(10), State: chat.AttachmentBlocked, Scan: chat.ScanInfected, Threat: "Eicar-Test-Signature"}
	got, err := s.FinishAttachmentScan(ctx, blocked)
	if err != nil || got.State != chat.AttachmentBlocked || got.Scan != chat.ScanInfected || got.Threat != "Eicar-Test-Signature" {
		t.Errorf("blocked: %+v, %v", got, err)
	}
	again := files.ScanFinish{ID: newer.ID, Lease: at(11), State: chat.AttachmentScanning, Scan: chat.ScanPending, Next: new(at(30))}
	if _, err := s.FinishAttachmentScan(ctx, again); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.ClaimAttachmentScan(ctx, at(29), at(40)); err != nil || ok {
		t.Errorf("claimed before its retry is due: %v, %v", ok, err)
	}
	retried, ok, err := s.ClaimAttachmentScan(ctx, at(30), at(40))
	if err != nil || !ok || retried.ID != newer.ID || retried.ScanAttempts != 2 {
		t.Errorf("retry: %+v, %v, %v", retried, ok, err)
	}
	if err := s.MarkAttachmentDeleted(ctx, newer.ID, at(41)); err != nil {
		t.Fatal(err)
	}
	backlog(t, s, at(50), 0, at(50))
}

// backfillQueue: the ready files without a scan, or released unchecked,
// newest first, each leased once; a retry keeps the file unscanned.
func backfillQueue(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	older, newer := upload(t, s, c.ID, ada, "older.txt", "text/plain", 1, 2), upload(t, s, c.ID, ada, "newer.txt", "text/plain", 1, 3)
	pending(t, s, c.ID, ada, 4)
	if n, err := s.AttachmentBackfillWaiting(ctx); err != nil || n != 2 {
		t.Errorf("waiting: %d, %v", n, err)
	}
	first, ok, err := s.ClaimAttachmentBackfill(ctx, at(5), at(10))
	if err != nil || !ok || first.ID != newer.ID || first.ScanAttempts != 1 {
		t.Fatalf("first claim: %+v, %v, %v", first, ok, err)
	}
	second, ok, err := s.ClaimAttachmentBackfill(ctx, at(5), at(11))
	if err != nil || !ok || second.ID != older.ID {
		t.Fatalf("second claim: %+v, %v, %v", second, ok, err)
	}
	if _, ok, err := s.ClaimAttachmentBackfill(ctx, at(5), at(12)); err != nil || ok {
		t.Errorf("a leased file claimed again: %v, %v", ok, err)
	}
	stale := files.ScanFinish{ID: newer.ID, Lease: at(9), State: chat.AttachmentReady, Scan: chat.ScanClean}
	if _, err := s.FinishAttachmentBackfill(ctx, stale); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("finished under a lost lease: %v", err)
	}
	blocked := files.ScanFinish{ID: newer.ID, Lease: at(10), State: chat.AttachmentBlocked, Scan: chat.ScanInfected, Threat: "Eicar"}
	got, err := s.FinishAttachmentBackfill(ctx, blocked)
	if err != nil || got.State != chat.AttachmentBlocked || got.Scan != chat.ScanInfected || got.Threat != "Eicar" {
		t.Errorf("blocked: %+v, %v", got, err)
	}
	got, err = s.FinishAttachmentBackfill(ctx, files.ScanFinish{ID: older.ID, Lease: at(11), State: chat.AttachmentReady, Next: new(at(30))})
	if err != nil || got.State != chat.AttachmentReady || got.Scan != chat.ScanNone {
		t.Errorf("tried again later: %+v, %v", got, err)
	}
	if _, ok, err := s.ClaimAttachmentBackfill(ctx, at(29), at(40)); err != nil || ok {
		t.Errorf("claimed before its retry is due: %v, %v", ok, err)
	}
	if n, err := s.AttachmentBackfillWaiting(ctx); err != nil || n != 1 {
		t.Errorf("waiting after: %d, %v", n, err)
	}
}
