// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package files

import (
	"context"
	"io"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Scanner is the malware scanner an admin set up (the scanning module,
// module.Ports.Scanner), reached through the egress rules. Without one
// every upload is ready once it is stored, as before scanning existed.
type Scanner interface {
	// ScanPolicy is what the admin chose; a policy that is not On scans
	// nothing.
	ScanPolicy(ctx context.Context) (ScanPolicy, error)
	// Scan sends a file's bytes and returns the scanner's verdict. An
	// error says the scanner could not tell (unreachable, switched off, an
	// answer it does not understand): the file waits and is tried again.
	Scan(ctx context.Context, f ScanFile) (Verdict, error)
	// Admins are who hear that the check of stored files blocked some
	// (SourceStoredFilesBlocked): their uploaders may be long gone.
	Admins(ctx context.Context) ([]uuid.UUID, error)
	// Pace says whether one more stored file may go to the scanner now, at
	// the admin's pace for the whole workspace (the check of stored files,
	// after the new uploads).
	Pace(ctx context.Context) (bool, error)
}

// ScanPolicy is how uploads are scanned.
type ScanPolicy struct {
	On bool
	// MaxSize is the largest file the scanner checks, in bytes.
	MaxSize int64
	// RefuseLarger refuses an upload over MaxSize; without it such a file
	// is stored and marked unscanned (chat.ScanTooLarge).
	RefuseLarger bool
	// ReleaseAfter releases a file unscanned (chat.ScanUnavailable) that
	// the scanner could not check within so long of its upload; zero holds
	// it until the scanner has checked it.
	ReleaseAfter time.Duration
	// Timeout bounds one try, the read of the file from storage included,
	// so a stalled read cannot outlive the lease (scanLease); zero is
	// scanLease less a minute.
	Timeout time.Duration
}

// ScanFile is one file for the scanner: its bytes and what the scanner
// may use to judge them, never who uploaded it or where.
type ScanFile struct {
	ID          uuid.UUID
	Name        string
	ContentType string
	Size        int64
	Body        io.Reader
}

// Verdict is the scanner's word on a file it checked.
type Verdict struct {
	Infected bool
	// Threat is the scanner's name for what it found, when it gave one.
	Threat string
}

// SetScanner sets the malware scanner; every role that serves uploads
// sets it before it serves (internal/app, corePorts).
func (s *Service) SetScanner(sc Scanner) { s.scanner = sc }

// scanPolicy is the admin's policy, or none without a scanner.
func (s *Service) scanPolicy(ctx context.Context) (ScanPolicy, error) {
	if s.scanner == nil {
		return ScanPolicy{}, nil
	}
	return s.scanner.ScanPolicy(ctx)
}

// settle settles an upload whose bytes are stored: ready at once when
// nothing scans it (no scanner, ciphertext of an end-to-end encrypted
// channel, a file over the size the scanner checks, each marked as such),
// else it waits for the scanner (chat.ScanPending) and the scan queue is
// woken.
func (s *Service) settle(ctx context.Context, att chat.Attachment, policy ScanPolicy, encrypted bool) (chat.Attachment, error) {
	switch {
	case !policy.On:
		return s.ready(ctx, att, chat.ScanNone)
	case encrypted:
		return s.ready(ctx, att, chat.ScanEncrypted)
	case att.Size > policy.MaxSize:
		return s.ready(ctx, att, chat.ScanTooLarge)
	}
	att.Scan = chat.ScanPending
	if err := s.store.MarkAttachmentReady(ctx, att.ID, att.Size, chat.AttachmentScanning, att.Scan, s.k.Now()); err != nil {
		return chat.Attachment{}, err
	}
	s.addStored(att.Size)
	s.scans.wake()
	return att, nil
}
