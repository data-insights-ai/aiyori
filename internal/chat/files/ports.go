// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package files

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// UploadStore stores an upload's row; imports store files through it too.
type UploadStore interface {
	InsertAttachment(ctx context.Context, a chat.Attachment) error
	AttachmentByID(ctx context.Context, id uuid.UUID) (chat.Attachment, error)
	// MarkAttachmentReady records the stored size, the next state and the
	// scanner's word on it, due at at when it is chat.ScanPending;
	// ErrNotFound when the attachment is deleted.
	MarkAttachmentReady(ctx context.Context, id uuid.UUID, size int64, state chat.AttachmentState, scan chat.Scan, at time.Time) error
}

// Store is what files keeps in chat's database: chat's store, the rows
// of uploads, a channel's files and the purge queue. chat's postgres
// store implements it.
type Store interface {
	chat.Store
	UploadStore
	// FilesOfChannel lists a channel's attached files of messages that are
	// not deleted, as the listing asks: of one kind unless empty, whose
	// name contains its text, in its order, behind its key.
	FilesOfChannel(ctx context.Context, channelID uuid.UUID, l FileListing) ([]chat.Attachment, error)
	// MarkStaleUploadsDeleted marks uploads that no message attached and
	// that are older than before.
	MarkStaleUploadsDeleted(ctx context.Context, before, at time.Time) error
	// KeepUpload keeps a free upload from the purge until at least until;
	// ErrNotFound when it is attached or deleted.
	KeepUpload(ctx context.Context, id uuid.UUID, until time.Time) error
	// ReleaseUpload gives a free upload of uploaderID back to the purge's
	// own time; nothing for another's, an attached or a deleted one.
	ReleaseUpload(ctx context.Context, id, uploaderID uuid.UUID) error
	// DeletedAttachments lists up to limit deleted attachments, the purge
	// queue, ordered by their deletion time.
	DeletedAttachments(ctx context.Context, limit int) ([]chat.Attachment, error)
	// RequeueDeletedAttachment moves a deleted attachment to the back of the
	// purge queue by setting its deletion time to at.
	RequeueDeletedAttachment(ctx context.Context, id uuid.UUID, at time.Time) error
	// SetAttachmentThumbnail records the size of an image's stored
	// thumbnail; ErrNotFound when the attachment is deleted.
	SetAttachmentThumbnail(ctx context.Context, id uuid.UUID, size chat.Size) error
	// DeleteAttachment removes the row of a deleted attachment.
	DeleteAttachment(ctx context.Context, id uuid.UUID) error
	// UploadedBytesOf is what the files uploaderID uploaded take, not
	// deleted ones; StoredBytes what every file takes.
	UploadedBytesOf(ctx context.Context, uploaderID uuid.UUID) (int64, error)
	StoredBytes(ctx context.Context) (int64, error)
	ScanQueue
	BackfillQueue
}

// ScanQueue is the files waiting for the malware scanner (chat.ScanPending).
type ScanQueue interface {
	// ClaimAttachmentScan leases the file due longest at now until until
	// for one try; false when none is due.
	ClaimAttachmentScan(ctx context.Context, now, until time.Time) (chat.Attachment, bool, error)
	// FinishAttachmentScan stores a try's outcome while its lease holds and
	// returns the file as it is now; ErrNotFound when the lease is lost or
	// the file deleted.
	FinishAttachmentScan(ctx context.Context, f ScanFinish) (chat.Attachment, error)
	// AttachmentScanBacklog is how many files wait and the upload time of
	// the oldest, now when none does.
	AttachmentScanBacklog(ctx context.Context, now time.Time) (int, time.Time, error)
}

// BackfillQueue is the files stored ready without a scan (chat.ScanNone,
// chat.ScanUnavailable): before scanning was on, while it was off, by an
// import or by an earlier release. They stay ready while they wait.
type BackfillQueue interface {
	// ClaimAttachmentBackfill leases the newest such file that is due at
	// now until until for one try; false when none is due.
	ClaimAttachmentBackfill(ctx context.Context, now, until time.Time) (chat.Attachment, bool, error)
	// FinishAttachmentBackfill stores a try's outcome while its lease
	// holds, as FinishAttachmentScan; an empty Scan keeps the file's, for
	// one tried again at Next.
	FinishAttachmentBackfill(ctx context.Context, f ScanFinish) (chat.Attachment, error)
	// AttachmentBackfillWaiting is how many such files wait.
	AttachmentBackfillWaiting(ctx context.Context) (int, error)
}

// ScanFinish is a try's outcome: the file's state and the scanner's word
// on it, and Next while it stays pending.
type ScanFinish struct {
	ID     uuid.UUID
	Lease  time.Time
	State  chat.AttachmentState
	Scan   chat.Scan
	Threat string
	Next   *time.Time
}
