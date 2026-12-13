// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
)

// InsertAttachment implements chat.Store.
func (s *Store) InsertAttachment(_ context.Context, a chat.Attachment) error {
	defer s.lock()()
	s.data.files[a.ID] = a
	return nil
}

// AttachmentByID implements chat.Store.
func (s *Store) AttachmentByID(_ context.Context, id uuid.UUID) (chat.Attachment, error) {
	defer s.lock()()
	a, ok := s.data.files[id]
	if !ok {
		return chat.Attachment{}, chat.ErrNotFound
	}
	return a, nil
}

// AttachmentForUpdate implements chat.Store; InTx already serializes.
func (s *Store) AttachmentForUpdate(ctx context.Context, id uuid.UUID) (chat.Attachment, error) {
	return s.AttachmentByID(ctx, id)
}

// MarkAttachmentReady implements chat.Store.
func (s *Store) MarkAttachmentReady(_ context.Context, id uuid.UUID, size int64, state chat.AttachmentState) error {
	defer s.lock()()
	a, ok := s.data.files[id]
	if !ok || a.DeletedAt != nil {
		return chat.ErrNotFound
	}
	a.Size, a.State = size, state
	s.data.files[id] = a
	return nil
}

// SetAttachmentThumbnail implements files.Store.
func (s *Store) SetAttachmentThumbnail(_ context.Context, id uuid.UUID, size chat.Size) error {
	defer s.lock()()
	a, ok := s.data.files[id]
	if !ok || a.DeletedAt != nil {
		return chat.ErrNotFound
	}
	a.Thumbnail = size
	s.data.files[id] = a
	return nil
}

// AttachToMessage implements chat.Store.
func (s *Store) AttachToMessage(_ context.Context, id, messageID uuid.UUID) error {
	defer s.lock()()
	a, ok := s.data.files[id]
	if !ok || a.DeletedAt != nil || a.Attached() {
		return chat.ErrNotFound
	}
	a.MessageID = messageID
	s.data.files[id] = a
	return nil
}

// AttachmentsOfMessages implements chat.Store.
func (s *Store) AttachmentsOfMessages(_ context.Context, channelID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID][]chat.Attachment, error) {
	defer s.lock()()
	out := map[uuid.UUID][]chat.Attachment{}
	for _, a := range s.data.files {
		if a.ChannelID == channelID && a.DeletedAt == nil && a.Attached() && slices.Contains(ids, a.MessageID) {
			out[a.MessageID] = append(out[a.MessageID], a)
		}
	}
	for _, files := range out {
		slices.SortFunc(files, func(x, y chat.Attachment) int { return x.ID.Compare(y.ID) })
	}
	return out, nil
}

// MarkAttachmentDeleted implements chat.Store.
func (s *Store) MarkAttachmentDeleted(_ context.Context, id uuid.UUID, at time.Time) error {
	defer s.lock()()
	s.markDeleted(func(a chat.Attachment) bool { return a.ID == id }, at)
	return nil
}

// MarkMessageAttachmentsDeleted implements chat.Store.
func (s *Store) MarkMessageAttachmentsDeleted(_ context.Context, messageID uuid.UUID, at time.Time) error {
	defer s.lock()()
	s.markDeleted(func(a chat.Attachment) bool { return a.Attached() && a.MessageID == messageID }, at)
	return nil
}

// MarkStaleUploadsDeleted implements chat.Store.
func (s *Store) MarkStaleUploadsDeleted(_ context.Context, before, at time.Time) error {
	defer s.lock()()
	s.markDeleted(func(a chat.Attachment) bool {
		return !a.Attached() && a.CreatedAt.Before(before) && (a.KeptUntil == nil || a.KeptUntil.Before(before))
	}, at)
	return nil
}

// KeepUpload implements files.Store.
func (s *Store) KeepUpload(_ context.Context, id uuid.UUID, until time.Time) error {
	defer s.lock()()
	a, ok := s.data.files[id]
	if !ok || a.DeletedAt != nil || a.Attached() {
		return chat.ErrNotFound
	}
	if a.KeptUntil == nil || a.KeptUntil.Before(until) {
		a.KeptUntil = &until
	}
	s.data.files[id] = a
	return nil
}

// ReleaseUpload implements files.Store.
func (s *Store) ReleaseUpload(_ context.Context, id, uploaderID uuid.UUID) error {
	defer s.lock()()
	a, ok := s.data.files[id]
	if ok && a.DeletedAt == nil && !a.Attached() && a.UploaderID == uploaderID {
		a.KeptUntil = nil
		s.data.files[id] = a
	}
	return nil
}

func (s *Store) markDeleted(match func(chat.Attachment) bool, at time.Time) {
	for id, a := range s.data.files {
		if a.DeletedAt == nil && match(a) {
			a.DeletedAt = &at
			s.data.files[id] = a
		}
	}
}

// DeletedAttachments implements chat.Store.
func (s *Store) DeletedAttachments(_ context.Context, limit int) ([]chat.Attachment, error) {
	defer s.lock()()
	var out []chat.Attachment
	for _, a := range s.data.files {
		if a.DeletedAt != nil && !s.keptFile(a) {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(x, y chat.Attachment) int { return x.DeletedAt.Compare(*y.DeletedAt) })
	return out[:min(limit, len(out))], nil
}

// DeleteAttachment implements chat.Store.
func (s *Store) DeleteAttachment(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	if a, ok := s.data.files[id]; ok && a.DeletedAt != nil {
		delete(s.data.files, id)
	}
	return nil
}

// RequeueDeletedAttachment implements chat.Store.
func (s *Store) RequeueDeletedAttachment(_ context.Context, id uuid.UUID, at time.Time) error {
	defer s.lock()()
	if a, ok := s.data.files[id]; ok && a.DeletedAt != nil {
		a.DeletedAt = &at
		s.data.files[id] = a
	}
	return nil
}

// Attachments returns every attachment row, deleted ones too (tests only).
func (s *Store) Attachments() []chat.Attachment {
	defer s.lock()()
	out := make([]chat.Attachment, 0, len(s.data.files))
	for _, a := range s.data.files {
		out = append(out, a)
	}
	return out
}

// FilesOfChannel implements chat.Store, with the PostgreSQL query's kinds
// and orders.
func (s *Store) FilesOfChannel(_ context.Context, channelID uuid.UUID, l files.FileListing) ([]chat.Attachment, error) {
	defer s.lock()()
	text := strings.ToLower(l.Text)
	var out []chat.Attachment
	for _, a := range s.data.files {
		m, ok := s.data.messages[a.MessageID]
		if a.ChannelID == channelID && a.DeletedAt == nil && a.Attached() && ok && !m.Deleted() &&
			(l.Kind == "" || kindOf(a.ContentType) == l.Kind) && strings.Contains(strings.ToLower(a.Name), text) {
			out = append(out, a)
		}
	}
	order := fileOrder(l.Sort)
	slices.SortFunc(out, order)
	if l.After != nil {
		after := chat.Attachment{ID: l.After.ID, Name: l.After.Name, Size: l.After.Size}
		out = slices.DeleteFunc(out, func(a chat.Attachment) bool { return order(a, after) <= 0 })
	}
	return out[:min(l.Limit, len(out))], nil
}

// fileOrder compares files in the order asked for, as the PostgreSQL store
// sorts them.
func fileOrder(sort files.FileSort) func(a, b chat.Attachment) int {
	return func(a, b chat.Attachment) int {
		switch sort {
		case files.SortByName:
			return cmp.Or(strings.Compare(a.Name, b.Name), a.ID.Compare(b.ID))
		case files.SortBySize:
			return cmp.Or(cmp.Compare(b.Size, a.Size), b.ID.Compare(a.ID))
		}
		return b.ID.Compare(a.ID)
	}
}

func kindOf(contentType string) files.FileKind {
	for prefix, kind := range map[string]files.FileKind{
		"image/": files.FileImage, "video/": files.FileVideo, "audio/": files.FileAudio, "text/": files.FileDocument,
	} {
		if strings.HasPrefix(contentType, prefix) {
			return kind
		}
	}
	if contentType == "application/pdf" {
		return files.FileDocument
	}
	return files.FileOther
}

// keptFile reports whether a hold keeps the file with its deleted message;
// the caller holds the lock.
func (s *Store) keptFile(a chat.Attachment) bool {
	_, ok := s.data.held[a.MessageID]
	return a.Attached() && ok
}

// UploadedBytesOf implements files.Store.
func (s *Store) UploadedBytesOf(_ context.Context, uploaderID uuid.UUID) (int64, error) {
	defer s.lock()()
	var n int64
	for _, a := range s.data.files {
		if a.DeletedAt == nil && a.UploaderID == uploaderID {
			n += a.Size
		}
	}
	return n, nil
}
