// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Upload stores a file in a channel the caller is a member of. It belongs
// to the caller until a message of theirs attaches it (Post, Edit); one
// that is never attached is purged (PurgeAttachments). At most
// WithMaxUploads are stored at once, and DefaultMaxUploadsPerCaller for one
// account; more wait until ctx ends.
func (s *Service) Upload(ctx context.Context, channelID uuid.UUID, in chat.Upload) (chat.Attachment, error) {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return chat.Attachment{}, err
	}
	if !a.Joined() {
		return chat.Attachment{}, chat.ErrForbidden
	}
	// An end-to-end encrypted channel gets files the browser encrypted,
	// whose key, name and type travel in the message; they are bytes under
	// a name that says nothing to the server, never shown inline
	// (docs/adr/0006-end-to-end-encryption.md).
	writable := s.k.Postable(ctx, a, chat.ActUpload)
	if a.Channel.Encrypted {
		if writable = chat.CiphertextWritable(a.Channel); writable == nil {
			writable = s.k.MayAct(ctx, a, chat.ActUpload)
		}
		in.ContentType, in.Name = chat.SealedContentType, chat.SealedFileName
	}
	if writable != nil {
		return chat.Attachment{}, writable
	}
	name, err := chat.NormalizeFileName(in.Name)
	if err != nil {
		return chat.Attachment{}, err
	}
	release, err := s.uploads.Acquire(ctx, a.Caller.UserID)
	if err != nil {
		return chat.Attachment{}, err
	}
	defer release()
	limit, by, policy, err := s.limits(ctx, a)
	if err != nil {
		return chat.Attachment{}, err
	}
	att := chat.Attachment{
		ID: uuid.NewV7(), ChannelID: channelID, UploaderID: a.Caller.UserID, Name: name,
		ContentType: chat.NormalizeContentType(in.ContentType), State: chat.AttachmentScanning, CreatedAt: s.k.Now(),
	}
	// The row comes first, so no blob exists without one: should the write
	// fail, the purge removes both.
	if err := s.store.InsertAttachment(ctx, att); err != nil {
		return chat.Attachment{}, err
	}
	body := &SizeLimit{r: in.Body, max: limit}
	ctx, done := storing(ctx, body)
	defer done()
	if err := s.k.Blobs().Put(ctx, att.BlobKey(), body, storage.ObjectMeta{ContentType: att.ContentType}); err != nil {
		// What the client did, whatever the blob store made of it: too much,
		// or a body its connection cut off (the api answers 408).
		switch {
		case body.n > body.max:
			err = chat.ErrTooLarge
		case body.err != nil:
			err = body.err
		}
		return chat.Attachment{}, errors.Join(s.Discard(ctx, att.ID), uploadError(err, body.max, by))
	}
	att.Size = body.n
	return s.settle(ctx, att, policy, a.Channel.Encrypted)
}

// ready marks a stored upload ready that no scanner checks, with why
// (scan), and makes an image's thumbnail.
func (s *Service) ready(ctx context.Context, att chat.Attachment, scan chat.Scan) (chat.Attachment, error) {
	att.State, att.Scan = chat.AttachmentReady, scan
	if err := s.store.MarkAttachmentReady(ctx, att.ID, att.Size, att.State, att.Scan, s.k.Now()); err != nil {
		return chat.Attachment{}, err
	}
	s.addStored(att.Size)
	att.Thumbnail = s.thumbnail(ctx, att)
	return att, nil
}

// limits is how large the caller's upload to a may be, what set that
// limit, and the scan policy it is stored under. The quota is read once
// the upload's slot is held: uploads waiting for one would otherwise each
// take the room left before any of them stored.
func (s *Service) limits(ctx context.Context, a chat.Access) (int64, bound, ScanPolicy, error) {
	rules, err := s.k.Rules(ctx)
	if err != nil {
		return 0, 0, ScanPolicy{}, err
	}
	limit, err := s.uploadLimit(ctx, a.Caller.UserID, rules.MaxUploadSize)
	if err != nil {
		return 0, 0, ScanPolicy{}, err
	}
	policy, err := s.scanPolicy(ctx)
	if err != nil {
		return 0, 0, ScanPolicy{}, fmt.Errorf("read the scan policy: %w", err)
	}
	by := boundWorkspace
	if limit < rules.MaxUploadSize {
		by = boundQuota
	}
	// Ciphertext is never scanned, so the scanner's size bounds none.
	if policy.On && policy.RefuseLarger && !a.Channel.Encrypted && policy.MaxSize < limit {
		limit, by = policy.MaxSize, boundScanner
	}
	return limit, by, policy, nil
}

// bound is what set an upload's size limit.
type bound int

const (
	boundWorkspace bound = iota
	boundQuota
	boundScanner
)

// uploadError keeps the size limit visible to the caller and every other
// failure for the log; by says what set the limit: the workspace, the
// storage quotas that left less, or the scanner's size, over which the
// admin chose to refuse files.
func uploadError(err error, limit int64, by bound) error {
	if errors.Is(err, chat.ErrTooLarge) {
		switch by {
		case boundQuota:
			return fmt.Errorf("%w: the storage quota leaves room for at most %s; delete files first", chat.ErrTooLarge, sizeText(limit))
		case boundScanner:
			return fmt.Errorf("%w: the malware scanner checks files of at most %s, and larger ones are refused", chat.ErrTooLarge, sizeText(limit))
		}
		return fmt.Errorf("%w: at most %s", chat.ErrTooLarge, sizeText(limit))
	}
	return fmt.Errorf("store the file: %w", err)
}

// DeleteUpload removes one of the caller's uploads that no message holds.
func (s *Service) DeleteUpload(ctx context.Context, id uuid.UUID) error {
	att, a, err := s.attachment(ctx, id)
	if err != nil {
		return err
	}
	if att.Attached() {
		return fmt.Errorf("%w: the file belongs to a message; delete the message", chat.ErrConflict)
	}
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		locked, err := tx.AttachmentForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if locked.Attached() {
			return fmt.Errorf("%w: the file belongs to a message; delete the message", chat.ErrConflict)
		}
		events.Counted()
		return tx.MarkAttachmentDeleted(ctx, id, s.k.Now())
	})
	if err == nil {
		s.k.Record(ctx, a.Caller, audit.AttachmentDeleted, "attachments/"+id.String(), map[string]string{"channelId": att.ChannelID.String()})
	}
	return err
}

// Download opens a file for the caller. It must be able to read the
// channel, as for its messages; an upload not attached yet is its
// uploader's alone. At most WithMaxDownloads are open at once, and
// WithMaxDownloadsPerCaller for one account; more wait until ctx ends.
// The caller closes the reader, which frees its slot.
func (s *Service) Download(ctx context.Context, id uuid.UUID) (chat.Attachment, io.ReadCloser, error) {
	att, a, err := s.attachment(ctx, id)
	if err != nil {
		return chat.Attachment{}, nil, err
	}
	if err := downloadable(att); err != nil {
		return chat.Attachment{}, nil, err
	}
	body, err := s.OpenBlob(ctx, a.Caller.UserID, att.BlobKey())
	if err != nil {
		return chat.Attachment{}, nil, err
	}
	return att, body, nil
}

// OpenBlob opens what the blob store keeps under key within one of the
// caller's download slots, which closing it frees; ErrNotFound when the
// store has nothing there. Modules that keep files in the same store
// (custom emoji) share the bound of downloads with it.
func (s *Service) OpenBlob(ctx context.Context, caller uuid.UUID, key string) (io.ReadCloser, error) {
	release, err := s.downloads.Acquire(ctx, caller)
	if err != nil {
		return nil, err
	}
	body, _, err := s.k.Blobs().Get(ctx, key)
	if err != nil {
		release()
		if errors.Is(err, storage.ErrObjectNotFound) {
			return nil, chat.ErrNotFound
		}
		return nil, fmt.Errorf("read the file: %w", err)
	}
	return &download{ReadCloser: body, release: release}, nil
}

// Uploading runs store within one of the caller's upload slots, so
// modules that write to the same blob store (custom emoji) share the
// bound of uploads with it.
func (s *Service) Uploading(ctx context.Context, caller uuid.UUID, store func() error) error {
	release, err := s.uploads.Acquire(ctx, caller)
	if err != nil {
		return err
	}
	defer release()
	return store()
}

// download gives its slot back when the caller closes it.
type download struct {
	io.ReadCloser
	release func()
}

func (d *download) Close() error {
	defer d.release()
	return d.ReadCloser.Close()
}

// attachment loads a file the caller may see: ErrNotFound for a deleted
// one, one in a channel the caller cannot read, and someone else's upload
// that no message holds yet.
func (s *Service) attachment(ctx context.Context, id uuid.UUID) (chat.Attachment, chat.Access, error) {
	att, err := s.store.AttachmentByID(ctx, id)
	if err != nil {
		return chat.Attachment{}, chat.Access{}, err
	}
	if att.DeletedAt != nil {
		return chat.Attachment{}, chat.Access{}, chat.ErrNotFound
	}
	a, err := s.k.ReadAccess(ctx, att.ChannelID)
	if err != nil {
		return chat.Attachment{}, chat.Access{}, err
	}
	if !att.Attached() && att.UploaderID != a.Caller.UserID {
		return chat.Attachment{}, chat.Access{}, chat.ErrNotFound
	}
	if !a.CanRead() {
		// An agent that is no member: only a file of a message its
		// grant reads, and so never one posted after the message that
		// asked it.
		m, err := s.store.MessageByID(ctx, att.MessageID)
		if err != nil {
			return chat.Attachment{}, chat.Access{}, err
		}
		if !a.Reads(m) {
			return chat.Attachment{}, chat.Access{}, chat.ErrNotFound
		}
	}
	return att, a, nil
}

// purgeBatch bounds the files one purge round removes.
const purgeBatch = 100

// PurgeAttachments removes for good what readers no longer see: files of
// deleted messages, deleted uploads, and uploads that no message attached
// within unattachedFor. It returns how many files it removed.
// The work role runs it in the background (internal/app). A file whose blob
// cannot be deleted goes to the back of the queue, so it is retried
// without holding up the others; the error reports every such file.
func (s *Service) PurgeAttachments(ctx context.Context, unattachedFor time.Duration) (int, error) {
	now := s.k.Now()
	if err := s.store.MarkStaleUploadsDeleted(ctx, now.Add(-unattachedFor), now); err != nil {
		return 0, err
	}
	gone, err := s.store.DeletedAttachments(ctx, purgeBatch)
	if err != nil {
		return 0, err
	}
	removed := 0
	var failed []error
	for _, att := range gone {
		if err := s.deleteBlobs(ctx, att); err != nil {
			failed = append(failed, fmt.Errorf("delete the file of attachment %s: %w", att.ID, err),
				s.store.RequeueDeletedAttachment(ctx, att.ID, now))
			continue
		}
		if err := s.store.DeleteAttachment(ctx, att.ID); err != nil {
			return removed, errors.Join(append(failed, err)...)
		}
		removed++
	}
	return removed, errors.Join(failed...)
}

// deleteBlobs deletes a file's bytes and, for an image, its thumbnail's.
// It tries the thumbnail whether or not the row names one, as a stored
// thumbnail whose size was never recorded must not outlive the file
// (retention, erasure); none there counts as deleted.
func (s *Service) deleteBlobs(ctx context.Context, att chat.Attachment) error {
	if att.Inline() {
		if err := s.k.Blobs().Delete(ctx, att.ThumbnailKey()); err != nil && !errors.Is(err, storage.ErrObjectNotFound) {
			return err
		}
	}
	return s.k.Blobs().Delete(ctx, att.BlobKey())
}

// finishTimeout bounds storing an upload once its whole body is in.
const finishTimeout = 30 * time.Second

// storing is the context for storing body and marking it ready: the
// client's cancel ends it only while the body still comes. Once it is in,
// a disconnect no longer leaves a scanning row and a failed upload;
// finishTimeout bounds what is left. done releases it.
func storing(ctx context.Context, body *SizeLimit) (context.Context, func()) {
	detached, cancel := context.WithCancelCause(context.WithoutCancel(ctx))
	var finish *time.Timer
	var mu sync.Mutex
	stop := context.AfterFunc(ctx, func() {
		if !body.done.Load() {
			cancel(context.Cause(ctx))
		}
	})
	body.onDone = func() {
		stop()
		// Ended while the body still came, before the AfterFunc ran.
		if ctx.Err() != nil {
			cancel(context.Cause(ctx))
		}
		mu.Lock()
		finish = time.AfterFunc(finishTimeout, func() { cancel(context.DeadlineExceeded) })
		mu.Unlock()
	}
	return detached, func() {
		stop()
		mu.Lock()
		if finish != nil {
			finish.Stop()
		}
		mu.Unlock()
		cancel(context.Canceled)
	}
}

// Attachment returns a file's record for the caller, who must be able to
// read its channel, as Download checks; the assistant module checks a
// script's input files with it (docs/explanation/agent-tools.md).
func (s *Service) Attachment(ctx context.Context, id uuid.UUID) (chat.Attachment, error) {
	att, _, err := s.attachment(ctx, id)
	return att, err
}

// sizeText is n bytes in MiB, or KiB or bytes below one MiB, rounded
// down, so the text never promises more room than there is.
func sizeText(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%d MiB", n>>20)
	case n >= 1<<10:
		return fmt.Sprintf("%d KiB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

// downloadable refuses a file that is not ready: one still stored or
// waiting for the scanner, and one the scanner blocked, which is never
// downloaded.
func downloadable(att chat.Attachment) error {
	switch att.State {
	case chat.AttachmentReady:
		return nil
	case chat.AttachmentBlocked:
		return fmt.Errorf("%w: the malware scanner found something in the file; it cannot be downloaded", chat.ErrForbidden)
	}
	return fmt.Errorf("%w: the file is still being checked", chat.ErrConflict)
}
