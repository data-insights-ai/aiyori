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
	// MarkAttachmentReady records the stored size and the next state;
	// ErrNotFound when the attachment is deleted.
	MarkAttachmentReady(ctx context.Context, id uuid.UUID, size int64, state chat.AttachmentState) error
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
}
