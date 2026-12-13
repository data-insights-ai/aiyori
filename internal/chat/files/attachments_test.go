// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package files_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

func read(t *testing.T, body io.ReadCloser) string {
	t.Helper()
	defer body.Close() //nolint:errcheck // read-only
	b, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAnUploadIsAttachedToAMessage(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	a := h.Upload(ada, c.ID, `C:\Users\ada\notes.txt`, "hello")
	if a.Name != "notes.txt" || a.Size != 5 || a.ContentType != "text/plain" || a.State != chat.AttachmentReady || a.UploaderID != adaID || a.Inline() {
		t.Errorf("upload: %+v", a)
	}
	m, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "", AttachmentIDs: []uuid.UUID{a.ID}})
	if err != nil || m.Markdown != "" || len(m.Attachments) != 1 || m.Attachments[0].MessageID != m.ID {
		t.Fatalf("post with only a file: %+v, %v", m, err)
	}
	page, _ := h.History.Messages(ada, c.ID, uuid.UUID{}, 0)
	if len(page.Items) != 1 || len(page.Items[0].Attachments) != 1 || page.Items[0].Attachments[0].ID != a.ID || page.Items[0].Attachments[0].Size != 5 {
		t.Errorf("listed: %+v", page.Items)
	}
	// Reading the channel is enough to download.
	bob, _ := h.Member()
	got, body, err := h.service.Download(bob, a.ID)
	if err != nil || got.ID != a.ID || read(t, body) != "hello" {
		t.Errorf("a reader downloads: %+v, %v", got, err)
	}
	if _, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "again", AttachmentIDs: []uuid.UUID{a.ID}}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("attached twice: %v", err)
	}
}

func TestOnlyTheUploaderAttachesFreeUploadsOfTheChannel(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	other := h.Channel(ada, "other", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // checked by the posts below
	mine := h.Upload(ada, c.ID, "a.txt", "a")
	elsewhere := h.Upload(ada, other.ID, "b.txt", "b")
	for name, ids := range map[string][]uuid.UUID{
		"someone else's":  {mine.ID},
		"unknown":         {uuid.NewV7()},
		"twice":           {mine.ID, mine.ID},
		"another channel": {elsewhere.ID},
	} {
		who := bob
		if name != "someone else's" {
			who = ada
		}
		if _, err := h.Messages.Post(who, c.ID, chat.NewMessage{Markdown: "x", AttachmentIDs: ids}); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A refused post attaches nothing and posts nothing.
	if page, _ := h.History.Messages(ada, c.ID, uuid.UUID{}, 0); slices.ContainsFunc(page.Items, func(m chat.MessageView) bool { return m.System == nil }) {
		t.Errorf("refused posts left %+v", page.Items)
	}
	if _, _, err := h.service.Download(bob, mine.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("someone else reads a free upload: %v", err)
	}
	if _, _, err := h.service.Download(ada, mine.ID); err != nil {
		t.Errorf("the uploader reads their free upload: %v", err)
	}
}

func TestAPrivateChannelHidesItsFilesFromAdmins(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "secret", chat.KindPrivate)
	a := h.Upload(ada, c.ID, "plan.txt", "plan")
	h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "see the plan", AttachmentIDs: []uuid.UUID{a.ID}}) //nolint:errcheck // the download below needs it
	admin, _ := h.Person(identity.RoleAdmin)
	if _, _, err := h.service.Download(admin, a.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an admin outside the channel: %v", err)
	}
	if _, err := h.service.Upload(admin, c.ID, chat.Upload{Name: "x", Body: strings.NewReader("x")}); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an admin uploads into it: %v", err)
	}
}

func TestUploadsAreCheckedAndLimited(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	if _, err := h.service.Upload(bob, c.ID, chat.Upload{Name: "x", Body: strings.NewReader("x")}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a non-member uploads: %v", err)
	}
	for _, bad := range []string{"", "  ", "\xff", strings.Repeat("n", 256), "../", "\u202e"} {
		if _, err := h.service.Upload(ada, c.ID, chat.Upload{Name: bad, Body: strings.NewReader("x")}); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("name %q: %v", bad, err)
		}
	}
	big := bytes.NewReader(make([]byte, chat.MaxAttachmentSize+1))
	if _, err := h.service.Upload(ada, c.ID, chat.Upload{Name: "big.bin", Body: big}); !errors.Is(err, chat.ErrTooLarge) {
		t.Errorf("too large: %v", err)
	}
	// A client the server cut off for stalling: the caller hears its read
	// error, not what the blob store made of it.
	cut := io.MultiReader(strings.NewReader("first bytes"), iotest.ErrReader(fmt.Errorf("read: %w", os.ErrDeadlineExceeded)))
	if _, err := h.service.Upload(ada, c.ID, chat.Upload{Name: "cut.bin", Body: cut}); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("cut off: %v", err)
	}
	exact := bytes.NewReader(make([]byte, chat.MaxAttachmentSize))
	if a, err := h.service.Upload(ada, c.ID, chat.Upload{Name: "max.bin", Body: exact}); err != nil || a.Size != chat.MaxAttachmentSize {
		t.Errorf("at the limit: %+v, %v", a, err)
	}
	h.Store.SetEncrypted(c.ID)
	// An encrypted channel takes the file the browser encrypted, as bytes.
	a, err := h.service.Upload(ada, c.ID, chat.Upload{Name: "salaries.png", ContentType: "image/png", Body: strings.NewReader("x")})
	if err != nil || a.ContentType != chat.SealedContentType || a.Name != chat.SealedFileName {
		t.Errorf("into an encrypted channel: %+v, %v", a, err)
	}
}

func TestAMessageHoldsAtMostTenFiles(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	var ids []uuid.UUID
	for range 11 {
		ids = append(ids, h.Upload(ada, c.ID, "f.txt", "f").ID)
	}
	if _, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "many", AttachmentIDs: ids}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("eleven files: %v", err)
	}
	m, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "ten", AttachmentIDs: ids[:10]})
	if err != nil || len(m.Attachments) != 10 {
		t.Fatalf("ten files: %d, %v", len(m.Attachments), err)
	}
	if _, err := h.Messages.Edit(ada, m.ID, nil, ids[10]); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("an eleventh by edit: %v", err)
	}
}

func TestAnEditAttachesMoreFiles(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	m := h.Post(ada, c.ID, "the report")
	h.Store.Events()
	a := h.Upload(ada, c.ID, "report.txt", "numbers")
	edited, err := h.Messages.Edit(ada, m.ID, nil, a.ID)
	if err != nil || edited.Markdown != "the report" || len(edited.Attachments) != 1 {
		t.Fatalf("attach by edit: %+v, %v", edited, err)
	}
	if versions, _ := h.History.History(ada, m.ID); len(versions) != 1 {
		t.Errorf("attaching only added a version: %d", len(versions))
	}
	if ev := h.Store.Events(); len(ev) != 1 || ev[0].Type != chat.MessageEdited || ev[0].MessageID != m.ID {
		t.Errorf("events: %+v", ev)
	}
	if _, err := h.Messages.Edit(ada, m.ID, nil); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("an edit without text or files: %v", err)
	}
}

func TestDeletedFilesArePurged(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	attached := h.Upload(ada, c.ID, "kept.txt", "kept")
	m, _ := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "with file", AttachmentIDs: []uuid.UUID{attached.ID}})
	removed := h.Upload(ada, c.ID, "removed.txt", "removed")
	h.Now = h.Now.Add(2 * time.Hour)
	fresh := h.Upload(ada, c.ID, "fresh.txt", "fresh")

	if err := h.service.DeleteUpload(ada, removed.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.service.DeleteUpload(ada, attached.ID); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("delete an attached file as upload: %v", err)
	}
	// Only the removed upload goes; fresh is within its hour.
	if n, err := h.service.PurgeAttachments(ada, time.Hour); err != nil || n != 1 {
		t.Errorf("first purge: %d, %v", n, err)
	}
	if _, _, err := h.service.Download(ada, fresh.ID); err != nil {
		t.Errorf("a fresh upload was purged: %v", err)
	}
	if err := h.Messages.Delete(ada, m.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.service.Download(ada, attached.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the file of a deleted message: %v", err)
	}
	if n, err := h.service.PurgeAttachments(ada, time.Hour); err != nil || n != 1 {
		t.Errorf("second purge: %d, %v", n, err)
	}
	if left := h.Store.Attachments(); len(left) != 1 || left[0].ID != fresh.ID {
		t.Errorf("rows left: %+v", left)
	}
	if h.Blobs.Len() != 1 {
		t.Errorf("%d blobs left, want 1", h.Blobs.Len())
	}
}

func TestAnUploadForgottenForADayIsPurged(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	old := h.Upload(ada, c.ID, "old.txt", "old")
	h.Now = h.Now.Add(25 * time.Hour)
	if n, err := h.service.PurgeAttachments(ada, 24*time.Hour); err != nil || n != 1 {
		t.Fatalf("purge: %d, %v", n, err)
	}
	if _, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "late", AttachmentIDs: []uuid.UUID{old.ID}}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("attach a purged upload: %v", err)
	}
}

// An upload a scheduled message keeps waits a day from its send time, and
// only the uploader's free uploads to the channel are kept.
func TestAKeptUploadWaitsForItsSendTime(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // checked by the keep below
	kept := h.Upload(ada, c.ID, "kept.txt", "kept")
	sendAt := h.Now.Add(48 * time.Hour)
	if err := h.service.KeepUploads(bob, c.ID, []uuid.UUID{kept.ID}, sendAt); !errors.Is(err, chat.ErrUploadUnavailable) {
		t.Errorf("keep someone else's upload: %v", err)
	}
	if err := h.service.KeepUploads(ada, c.ID, []uuid.UUID{kept.ID}, sendAt); err != nil {
		t.Fatal(err)
	}
	if err := h.service.KeepUploads(ada, c.ID, []uuid.UUID{kept.ID}, h.Now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	h.Now = sendAt.Add(23 * time.Hour)
	if n, err := h.service.PurgeAttachments(ada, 24*time.Hour); err != nil || n != 0 {
		t.Fatalf("purge before its day after the send time: %d, %v", n, err)
	}
	h.Now = sendAt.Add(25 * time.Hour)
	if n, err := h.service.PurgeAttachments(ada, 24*time.Hour); err != nil || n != 1 {
		t.Fatalf("purge after it: %d, %v", n, err)
	}
	if err := h.service.KeepUploads(ada, c.ID, []uuid.UUID{kept.ID}, h.Now.Add(time.Hour)); !errors.Is(err, chat.ErrUploadUnavailable) {
		t.Errorf("keep a purged upload: %v", err)
	}
}

func TestDownloadsWaitForAFreeSlot(t *testing.T) {
	h := newHarness(t)
	h.on(h.Blobs, files.WithMaxDownloads(1))
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	a := h.Upload(ada, c.ID, "a.txt", "a")
	_, first, err := h.service.Download(ada, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	waiting, stop := context.WithCancel(ada)
	stop()
	if _, _, err := h.service.Download(waiting, a.ID); !errors.Is(err, context.Canceled) {
		t.Errorf("a second download while the slot is taken: %v", err)
	}
	first.Close() //nolint:errcheck // frees the slot
	first.Close() //nolint:errcheck // a second close frees nothing more
	_, second, err := h.service.Download(ada, a.ID)
	if err != nil {
		t.Fatalf("after the first closed: %v", err)
	}
	if read(t, second) != "a" {
		t.Error("wrong content")
	}
}

// stuckBlobs fails to delete one key, as a blob store that is down for it.
type stuckBlobs struct {
	chat.BlobStore
	stuck string
}

func (b stuckBlobs) Delete(ctx context.Context, key string) error {
	if key == b.stuck {
		return errors.New("blob store unavailable")
	}
	return b.BlobStore.Delete(ctx, key)
}

func TestAFailedBlobDeleteHoldsUpNoOtherFile(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	first := h.Upload(ada, c.ID, "first.txt", "1")
	second := h.Upload(ada, c.ID, "second.txt", "2")
	h.on(stuckBlobs{BlobStore: h.Blobs, stuck: first.BlobKey()})
	h.service.DeleteUpload(ada, first.ID)  //nolint:errcheck // checked by the purge below
	h.service.DeleteUpload(ada, second.ID) //nolint:errcheck // checked by the purge below
	h.Now = h.Now.Add(time.Minute)
	n, err := h.service.PurgeAttachments(ada, time.Hour)
	if n != 1 || err == nil || !strings.Contains(err.Error(), first.ID.String()) {
		t.Errorf("purge past a stuck file: %d, %v", n, err)
	}
	left := h.Store.Attachments()
	if len(left) != 1 || left[0].ID != first.ID || !left[0].DeletedAt.Equal(h.Now) {
		t.Errorf("the stuck file is not requeued: %+v", left)
	}
}

func TestAnEditWithFilesStillNeedsRealText(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	m := h.Post(ada, c.ID, "the report")
	for _, blank := range []string{"", "  \n"} {
		a := h.Upload(ada, c.ID, "f.txt", "f")
		if _, err := h.Messages.Edit(ada, m.ID, &blank, a.ID); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("edit to %q with a file: %v", blank, err)
		}
	}
}

func TestOneCallerCannotTakeEveryDownloadSlot(t *testing.T) {
	h := newHarness(t)
	h.on(h.Blobs, files.WithMaxDownloads(3), files.WithMaxDownloadsPerCaller(1))
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	a := h.Upload(ada, c.ID, "a.txt", "a")
	h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "", AttachmentIDs: []uuid.UUID{a.ID}}) //nolint:errcheck // bob reads it below
	_, mine, err := h.service.Download(ada, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer mine.Close() //nolint:errcheck // read-only
	waiting, stop := context.WithCancel(ada)
	stop()
	if _, _, err := h.service.Download(waiting, a.ID); !errors.Is(err, context.Canceled) {
		t.Errorf("ada over her share: %v", err)
	}
	_, his, err := h.service.Download(bob, a.ID)
	if err != nil {
		t.Fatalf("bob while ada holds her share: %v", err)
	}
	if read(t, his) != "a" {
		t.Error("wrong content")
	}
}

// slowStore reads the whole body before it stores, as rho-kit's
// encryption does, calls afterRead, and checks ctx, as a backend would.
type slowStore struct {
	chat.BlobStore
	afterRead func()
}

func (s slowStore) Put(ctx context.Context, key string, r io.Reader, meta storage.ObjectMeta) error {
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	s.afterRead()
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.BlobStore.Put(ctx, key, bytes.NewReader(b), meta)
}

// cancelAt cancels once the body has given at bytes.
type cancelAt struct {
	r      io.Reader
	at, n  int
	cancel context.CancelFunc
}

func (c *cancelAt) Read(p []byte) (int, error) {
	n, err := c.r.Read(p[:min(len(p), 1)])
	c.n += n
	if c.n >= c.at {
		c.cancel()
	}
	return n, err
}

// A client that leaves once its whole body is in still gets its file
// stored and ready; one that leaves before ends the upload.
func TestAnUploadFinishesWhenTheClientLeavesAtTheEnd(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	ctx, cancel := context.WithCancel(ada)
	h.on(slowStore{BlobStore: h.Blobs, afterRead: cancel})
	a, err := h.service.Upload(ctx, c.ID, chat.Upload{Name: "end.txt", Body: strings.NewReader("hello")})
	if err != nil || a.State != chat.AttachmentReady || a.Size != 5 {
		t.Fatalf("left at the end: %+v, %v", a, err)
	}

	ctx, cancel = context.WithCancel(ada)
	h.on(slowStore{BlobStore: h.Blobs, afterRead: func() {}})
	_, err = h.service.Upload(ctx, c.ID, chat.Upload{Name: "early.txt", Body: &cancelAt{r: strings.NewReader("hello"), at: 2, cancel: cancel}})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("left early: %v, want canceled", err)
	}
}

// The storage quotas bound what one account's files and all files take:
// an upload past what is left is refused, naming the room left, and so is
// any once a quota is used up.
func TestUploadsStayInsideTheStorageQuotas(t *testing.T) {
	h := newHarness(t, files.WithQuota(10, 15))
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the uploads below need it
	upload := func(ctx context.Context, body string) error {
		_, err := h.service.Upload(ctx, c.ID, chat.Upload{Name: "a.txt", ContentType: "text/plain", Body: strings.NewReader(body)})
		return err
	}
	if err := upload(ada, "12345678"); err != nil {
		t.Fatal(err)
	}
	if err := upload(ada, "123"); !errors.Is(err, chat.ErrTooLarge) || !strings.Contains(err.Error(), "quota leaves room for at most 2 bytes") {
		t.Errorf("past the account's quota: %v, want the room it leaves", err)
	}
	if err := upload(bob, "12345678"); !errors.Is(err, chat.ErrTooLarge) {
		t.Errorf("past the workspace's quota: %v", err)
	}
	if err := upload(bob, "1234567"); err != nil {
		t.Errorf("what the workspace's quota leaves: %v", err)
	}
	if err := upload(bob, "1"); !errors.Is(err, chat.ErrTooLarge) {
		t.Errorf("a used-up quota: %v", err)
	}
}

// An upload is attached only once it is stored to its end and scanned.
func TestAnUploadStillBeingStoredIsNotAttached(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	att := chat.Attachment{ID: uuid.NewV7(), ChannelID: c.ID, UploaderID: adaID, Name: "a.txt", ContentType: "text/plain",
		State: chat.AttachmentScanning, CreatedAt: h.Now}
	if err := h.Store.InsertAttachment(t.Context(), att); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Messages.Post(ada, c.ID, chat.NewMessage{AttachmentIDs: []uuid.UUID{att.ID}}); !errors.Is(err, chat.ErrUploadUnavailable) {
		t.Errorf("attached while scanning: %v", err)
	}
}

// countedQuota counts the reads of an account's stored bytes.
type countedQuota struct {
	files.Store
	reads int
}

func (s *countedQuota) UploadedBytesOf(ctx context.Context, uploaderID uuid.UUID) (int64, error) {
	s.reads++
	return s.Store.UploadedBytesOf(ctx, uploaderID)
}

// An upload reads the quota only once it holds its slot: uploads waiting
// for one would otherwise each take the room left before any of them
// stored. The second upload, which never gets the slot, reads nothing.
func TestAnUploadReadsTheQuotaOnlyWithItsSlot(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	store := &countedQuota{Store: h.Store}
	var second error
	gaveUp, stop := context.WithCancel(ada)
	stop()
	blobs := slowStore{BlobStore: h.Blobs, afterRead: func() {
		_, second = h.service.Upload(gaveUp, c.ID, chat.Upload{Name: "b.txt", Body: strings.NewReader("123")})
	}}
	core := chat.NewService(h.Store, h.Accounts, blobs, chat.WithClock(func() time.Time { return h.Now }))
	h.service.core, h.service.Service = core, files.New(core, store, files.WithQuota(10, 0), files.WithMaxUploads(1))
	_, err := h.service.Upload(ada, c.ID, chat.Upload{Name: "a.txt", Body: strings.NewReader("12345678")})
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(second, context.Canceled) || store.reads != 1 {
		t.Errorf("an upload that never got a slot: %v, %d quota reads, want canceled and only the first upload's read", second, store.reads)
	}
}
