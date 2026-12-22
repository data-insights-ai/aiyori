// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/schema"
)

// InsertAttachment implements chat.Store.
func (s *Store) InsertAttachment(ctx context.Context, a chat.Attachment) error {
	return schema.Err(s.q(ctx).InsertAttachment(ctx, gen.InsertAttachmentParams{
		ID: a.ID, ChannelID: a.ChannelID, UploaderID: a.UploaderID, Name: a.Name, ContentType: a.ContentType,
		Size: a.Size, State: string(a.State), CreatedAt: a.CreatedAt,
	}))
}

// AttachmentByID implements chat.Store.
func (s *Store) AttachmentByID(ctx context.Context, id uuid.UUID) (chat.Attachment, error) {
	a, err := s.q(ctx).AttachmentByID(ctx, id)
	return schema.Attachment(a), schema.Err(err)
}

// AttachmentForUpdate implements chat.Store.
func (s *Store) AttachmentForUpdate(ctx context.Context, id uuid.UUID) (chat.Attachment, error) {
	a, err := s.q(ctx).AttachmentForUpdate(ctx, id)
	return schema.Attachment(a), schema.Err(err)
}

// MarkAttachmentReady implements chat.Store.
func (s *Store) MarkAttachmentReady(ctx context.Context, id uuid.UUID, size int64, state chat.AttachmentState, scan chat.Scan, at time.Time) error {
	return schema.One(s.q(ctx).MarkAttachmentReady(ctx, gen.MarkAttachmentReadyParams{
		ID: id, Size: size, State: string(state), Scan: ptr(string(scan)), At: at,
	}))
}

// ClaimAttachmentScan implements files.Store.
func (s *Store) ClaimAttachmentScan(ctx context.Context, now, until time.Time) (chat.Attachment, bool, error) {
	a, err := s.q(ctx).ClaimAttachmentScan(ctx, gen.ClaimAttachmentScanParams{Now: &now, Until: &until})
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.Attachment{}, false, nil
	}
	return schema.Attachment(a), err == nil, err
}

// FinishAttachmentScan implements files.Store.
func (s *Store) FinishAttachmentScan(ctx context.Context, f files.ScanFinish) (chat.Attachment, error) {
	a, err := s.q(ctx).FinishAttachmentScan(ctx, gen.FinishAttachmentScanParams{
		ID: f.ID, Lease: &f.Lease, State: string(f.State), Scan: ptr(string(f.Scan)), Threat: ptr(f.Threat), Next: f.Next,
	})
	return schema.Attachment(a), schema.Err(err)
}

// AttachmentScanBacklog implements files.Store.
func (s *Store) AttachmentScanBacklog(ctx context.Context, now time.Time) (int, time.Time, error) {
	b, err := s.q(ctx).AttachmentScanBacklog(ctx, now)
	return int(b.Waiting), b.Oldest, err
}

// ClaimAttachmentBackfill implements files.Store.
func (s *Store) ClaimAttachmentBackfill(ctx context.Context, now, until time.Time) (chat.Attachment, bool, error) {
	a, err := s.q(ctx).ClaimAttachmentBackfill(ctx, gen.ClaimAttachmentBackfillParams{Now: &now, Until: &until})
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.Attachment{}, false, nil
	}
	return schema.Attachment(a), err == nil, err
}

// FinishAttachmentBackfill implements files.Store.
func (s *Store) FinishAttachmentBackfill(ctx context.Context, f files.ScanFinish) (chat.Attachment, error) {
	a, err := s.q(ctx).FinishAttachmentBackfill(ctx, gen.FinishAttachmentBackfillParams{
		ID: f.ID, Lease: &f.Lease, State: string(f.State), Scan: ptr(string(f.Scan)), Threat: ptr(f.Threat), Next: f.Next,
	})
	return schema.Attachment(a), schema.Err(err)
}

// AttachmentBackfillWaiting implements files.Store.
func (s *Store) AttachmentBackfillWaiting(ctx context.Context) (int, error) {
	n, err := s.q(ctx).AttachmentBackfillWaiting(ctx)
	return int(n), err
}

// SetAttachmentThumbnail implements files.Store.
func (s *Store) SetAttachmentThumbnail(ctx context.Context, id uuid.UUID, size chat.Size) error {
	return schema.One(s.q(ctx).SetAttachmentThumbnail(ctx, gen.SetAttachmentThumbnailParams{
		ID: id, Width: safecast.IntToInt32(size.Width), Height: safecast.IntToInt32(size.Height),
	}))
}

// AttachToMessage implements chat.Store.
func (s *Store) AttachToMessage(ctx context.Context, id, messageID uuid.UUID) error {
	return schema.One(s.q(ctx).AttachToMessage(ctx, gen.AttachToMessageParams{ID: id, MessageID: &messageID}))
}

// AttachmentsOfMessages implements chat.Store.
func (s *Store) AttachmentsOfMessages(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID][]chat.Attachment, error) {
	rows, err := s.q(ctx).AttachmentsOfMessages(ctx, gen.AttachmentsOfMessagesParams{ChannelID: channelID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]chat.Attachment{}
	for _, r := range rows {
		a := schema.Attachment(r)
		out[a.MessageID] = append(out[a.MessageID], a)
	}
	return out, nil
}

// MarkAttachmentDeleted implements chat.Store.
func (s *Store) MarkAttachmentDeleted(ctx context.Context, id uuid.UUID, at time.Time) error {
	return s.q(ctx).MarkAttachmentDeleted(ctx, gen.MarkAttachmentDeletedParams{ID: id, DeletedAt: &at})
}

// MarkMessageAttachmentsDeleted implements chat.Store.
func (s *Store) MarkMessageAttachmentsDeleted(ctx context.Context, messageID uuid.UUID, at time.Time) error {
	return s.q(ctx).MarkMessageAttachmentsDeleted(ctx, gen.MarkMessageAttachmentsDeletedParams{MessageID: &messageID, DeletedAt: &at})
}

// MarkStaleUploadsDeleted implements chat.Store.
func (s *Store) MarkStaleUploadsDeleted(ctx context.Context, before, at time.Time) error {
	return s.q(ctx).MarkStaleUploadsDeleted(ctx, gen.MarkStaleUploadsDeletedParams{Before: before, At: &at})
}

// KeepUpload implements files.Store.
func (s *Store) KeepUpload(ctx context.Context, id uuid.UUID, until time.Time) error {
	return schema.One(s.q(ctx).KeepUpload(ctx, gen.KeepUploadParams{ID: id, KeptUntil: &until}))
}

// ReleaseUpload implements files.Store.
func (s *Store) ReleaseUpload(ctx context.Context, id, uploaderID uuid.UUID) error {
	return s.q(ctx).ReleaseUpload(ctx, gen.ReleaseUploadParams{ID: id, UploaderID: uploaderID})
}

// DeletedAttachments implements chat.Store.
func (s *Store) DeletedAttachments(ctx context.Context, limit int) ([]chat.Attachment, error) {
	rows, err := s.q(ctx).DeletedAttachments(ctx, safecast.IntToInt32(min(limit, 1000)))
	if err != nil {
		return nil, err
	}
	return schema.Attachments(rows), nil
}

// DeleteAttachment implements chat.Store.
func (s *Store) DeleteAttachment(ctx context.Context, id uuid.UUID) error {
	return s.q(ctx).DeleteAttachment(ctx, id)
}

// RequeueDeletedAttachment implements chat.Store.
func (s *Store) RequeueDeletedAttachment(ctx context.Context, id uuid.UUID, at time.Time) error {
	return s.q(ctx).RequeueDeletedAttachment(ctx, gen.RequeueDeletedAttachmentParams{ID: id, DeletedAt: &at})
}

// FilesOfChannel implements chat.Store: one query per order, each on its
// own index, so a page costs its rows whatever the channel holds.
func (s *Store) FilesOfChannel(ctx context.Context, channelID uuid.UUID, l files.FileListing) ([]chat.Attachment, error) {
	pattern := ""
	if l.Text != "" {
		pattern = "%" + schema.Like(l.Text) + "%"
	}
	kind, limit := ptr(string(l.Kind)), safecast.IntToInt32(min(l.Limit, 1000))
	var after files.FileKey
	if l.After != nil {
		after = *l.After
	}
	b := readBounds(l.Within)
	var (
		rows []gen.ChatAttachment
		err  error
	)
	switch l.Sort {
	case files.SortByName:
		rows, err = s.q(ctx).FilesOfChannelByName(ctx, gen.FilesOfChannelByNameParams{
			ChannelID: channelID, Kind: kind, Pattern: pattern, RowLimit: limit,
			Bounded: b.bounded, ReadIds: b.ids, ReadUpTo: b.upTo, ThreadRoots: b.roots, ThreadUpTos: b.upTos,
			Continues: l.After != nil, AfterName: after.Name, AfterID: after.ID,
		})
	case files.SortBySize:
		rows, err = s.q(ctx).FilesOfChannelBySize(ctx, gen.FilesOfChannelBySizeParams{
			ChannelID: channelID, Kind: kind, Pattern: pattern, RowLimit: limit,
			Bounded: b.bounded, ReadIds: b.ids, ReadUpTo: b.upTo, ThreadRoots: b.roots, ThreadUpTos: b.upTos,
			Continues: l.After != nil, AfterSize: after.Size, AfterID: after.ID,
		})
	default:
		rows, err = s.q(ctx).FilesOfChannelNewest(ctx, gen.FilesOfChannelNewestParams{
			ChannelID: channelID, Kind: kind, Pattern: pattern, RowLimit: limit,
			Bounded: b.bounded, ReadIds: b.ids, ReadUpTo: b.upTo, ThreadRoots: b.roots, ThreadUpTos: b.upTos,
			Continues: l.After != nil, AfterID: after.ID,
		})
	}
	return schema.Attachments(rows), err
}

// queryBounds are chat.ReadBounds as the queries take them:
// unbounded for nil, and the threads as two arrays of the same length.
type queryBounds struct {
	bounded           bool
	ids, roots, upTos []uuid.UUID
	upTo              *uuid.UUID
	// from and to are the ends of what they read (chat.ReadBounds.Span).
	from, to uuid.UUID
}

func readBounds(b *chat.ReadBounds) queryBounds {
	q := queryBounds{ids: []uuid.UUID{}, roots: []uuid.UUID{}, upTos: []uuid.UUID{}}
	if b == nil {
		return q
	}
	q.bounded, q.ids = true, append(q.ids, b.Messages...)
	q.from, q.to = b.Span()
	if b.UpTo != (uuid.UUID{}) {
		q.upTo = &b.UpTo
	}
	for _, t := range b.Threads {
		q.roots, q.upTos = append(q.roots, t.Root), append(q.upTos, t.UpTo)
	}
	return q
}

// UploadedBytesOf implements files.Store.
func (s *Store) UploadedBytesOf(ctx context.Context, uploaderID uuid.UUID) (int64, error) {
	return s.q(ctx).UploadedBytesOf(ctx, uploaderID)
}
