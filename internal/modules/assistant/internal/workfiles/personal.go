// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workfiles

import (
	"context"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// Written is a file a person's run wrote last, where it is.
type Written struct {
	Stored
	Conversation
}

// Personal is what the store keeps of a person: the files their runs
// wrote last. Erasing and expiring return the blobs that go.
type Personal interface {
	WrittenBy(ctx context.Context, person uuid.UUID) ([]Written, error)
	EraseWrittenBy(ctx context.Context, person uuid.UUID) ([]string, error)
	ExpireFiles(ctx context.Context, e records.Expiry) ([]string, error)
}

// ExportedFile is a workspace file in a person's export: where it is,
// its name, size and time, and its text when it is text.
type ExportedFile struct {
	ChannelID    uuid.UUID
	ThreadRootID uuid.UUID
	Path         string
	Size         int64
	UpdatedAt    time.Time
	// Text is the file's content when it is UTF-8 text; empty for a
	// binary file, which the export names by size alone.
	Text string
}

// FilesOf are the files the person's runs wrote last, for their export.
func (s *Service) FilesOf(ctx context.Context, person uuid.UUID) ([]ExportedFile, error) {
	written, err := s.p.Store.WrittenBy(ctx, person)
	if err != nil {
		return nil, err
	}
	out := make([]ExportedFile, len(written))
	for i, w := range written {
		content, err := s.bytes(ctx, w.Stored)
		if err != nil {
			return nil, err
		}
		out[i] = ExportedFile{ChannelID: w.ChannelID, ThreadRootID: w.ThreadRootID, Path: w.Path, Size: w.Size, UpdatedAt: w.UpdatedAt}
		if utf8.Valid(content) {
			out[i].Text = string(content)
		}
	}
	return out, nil
}

// EraseFilesOf deletes the files the person's runs wrote last, with
// their bytes.
func (s *Service) EraseFilesOf(ctx context.Context, person uuid.UUID) error {
	blobs, err := s.p.Store.EraseWrittenBy(ctx, person)
	if err != nil {
		return err
	}
	return s.deleteBlobs(ctx, blobs)
}

// ExpireFiles deletes the files written before a retention period, of
// one channel or of every channel, and counts them.
func (s *Service) ExpireFiles(ctx context.Context, e records.Expiry) (int, error) {
	blobs, err := s.p.Store.ExpireFiles(ctx, e)
	if err != nil {
		return 0, err
	}
	return len(blobs), s.deleteBlobs(ctx, blobs)
}

func (s *Service) deleteBlobs(ctx context.Context, blobs []string) error {
	var errs []error
	for _, b := range blobs {
		if err := s.p.Blobs.Delete(ctx, b); err != nil {
			errs = append(errs, fmt.Errorf("delete a workspace file: %w", err))
		}
	}
	return errors.Join(errs...)
}
