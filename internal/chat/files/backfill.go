// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package files

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/resilience/v2/retry"
	"github.com/bds421/rho-kit/runtime/v2/batchworker"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// The check of the files stored without a scan (BackfillQueue): before
// scanning was on, while it was off, by an import or by an earlier release
// after a rollback. They stay ready while they wait, as they were, and a
// round takes at most backfillBatch of them, one at a time, and only once
// no new upload waits (DrainScans), so new uploads always go first. The
// scanner paces them for the whole workspace (Scanner.Pace). A try that fails waits
// backfillRetry: a scanner that is down holds up nobody's work here.
const backfillBatch = 4

var backfillRetry = retry.Policy{MaxRetries: -1, BaseDelay: time.Minute, MaxDelay: 6 * time.Hour, Factor: 2, FullJitter: true}

// SourceStoredFilesBlocked is the notification that tells the admins the
// check of stored files blocked some; their uploaders may be long gone.
const SourceStoredFilesBlocked notify.Source = "storedFilesBlocked"

// storedBlockedLine is what its push says, with how many it blocked.
func storedBlockedLine(n int) notify.Line {
	count := strconv.Itoa(n)
	return notify.Line{
		"en": "Stored files the malware scanner blocked: " + count,
		"de": "Gespeicherte Dateien, die der Malware-Scanner gesperrt hat: " + count,
		"es": "Archivos guardados que el analizador de malware bloqueó: " + count,
	}
}

// scanningChanged is the scanning module's realtime event: a copy on
// each admin's own topic says how many stored files wait changed, so their
// settings page refetches (getScanningSettings, backfillWaiting).
const scanningChanged chat.EventType = "scanning.changed"

// progressEvery is how often at most the admins hear that the count of
// stored files still to check changed: each event has every admin page
// count them anew.
const progressEvery = 10 * time.Second

// backfillProgress is how many stored files waited when the admins last
// heard, -1 before they first did, and when they heard.
type backfillProgress struct {
	mu   sync.Mutex
	told int
	at   time.Time
}

// BackfillWaiting is how many stored files still wait for their first
// check, for the admins (the scanning module's settings).
func (s *Service) BackfillWaiting(ctx context.Context) (int, error) {
	return s.store.AttachmentBackfillWaiting(ctx)
}

// drainBackfill checks up to backfillBatch stored files, as the pace
// allows, and tells the admins of those it blocked. It returns how many it
// claimed.
func (s *Service) drainBackfill(ctx context.Context) (int, error) {
	policy, err := s.scanPolicy(ctx)
	if err != nil || !policy.On {
		return 0, err
	}
	var (
		mu      sync.Mutex
		blocked []uuid.UUID
	)
	var exhausted bool // no stored file was left to claim, not the pace
	claim := func(ctx context.Context, now, until time.Time) (chat.Attachment, bool, error) {
		if ok, err := s.scanner.Pace(ctx); err != nil || !ok {
			return chat.Attachment{}, false, err
		}
		att, ok, err := s.store.ClaimAttachmentBackfill(ctx, now, until)
		if err == nil && !ok {
			mu.Lock()
			defer mu.Unlock()
			exhausted = true
		}
		return att, ok, err
	}
	finish := func(ctx context.Context, att chat.Attachment, t scanTry, lease time.Time) error {
		done, err := s.finishBackfill(ctx, att, t, lease)
		if err == nil && done.State == chat.AttachmentBlocked {
			mu.Lock()
			defer mu.Unlock()
			blocked = append(blocked, done.ID)
		}
		return err
	}
	lease := batchworker.Lease{Duration: scanLease, Batch: backfillBatch, Now: s.k.Now}
	n, err := batchworker.DrainLeased(ctx, lease, claim, s.checkStored, finish)
	if len(blocked) > 0 {
		err = errors.Join(err, s.tellAdmins(ctx, blocked))
	}
	// Once none is left the admins hear it even when the pace stopped the
	// round before; changed keeps an idle round from telling them again.
	if (n > 0 && s.scans.progress.due(s.k.Now())) || exhausted {
		err = errors.Join(err, s.showProgress(ctx))
	}
	return n, err
}

// showProgress tells the admins' open pages that the count of stored
// files still to check changed (ids only: they refetch it): at most every
// progressEvery, and once none is left.
func (s *Service) showProgress(ctx context.Context) error {
	waiting, err := s.store.AttachmentBackfillWaiting(ctx)
	if err != nil || !s.scans.progress.changed(waiting, s.k.Now()) {
		return err
	}
	admins, err := s.scanner.Admins(ctx)
	if err != nil || len(admins) == 0 {
		return err
	}
	return chat.InTxAs(ctx, s.k, func(_ context.Context, _ Store, events *chat.Events) error {
		for _, admin := range admins {
			events.Add(chat.Event{Type: scanningChanged, Topic: chat.UserTopic(admin), UserID: admin})
		}
		return nil
	})
}

// due says whether progressEvery passed since the admins last heard.
func (p *backfillProgress) due(now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return now.Sub(p.at) >= progressEvery
}

// changed records the count of stored files still waiting and says
// whether it differs from the one the admins last heard of.
func (p *backfillProgress) changed(waiting int, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.told == waiting {
		return false
	}
	p.told, p.at = waiting, now
	return true
}

// checkStored sends a stored file to the scanner, unless no scanner may
// check it: ciphertext of an end-to-end encrypted channel, or a file over
// the size it checks, which are marked as such.
func (s *Service) checkStored(ctx context.Context, att chat.Attachment) scanTry {
	policy, err := s.scanPolicy(ctx)
	if err != nil || !policy.On {
		return scanTry{policy: policy, err: err}
	}
	c, err := s.store.ChannelByID(ctx, att.ChannelID)
	switch {
	case err != nil:
		return scanTry{policy: policy, err: err}
	case c.Encrypted:
		return scanTry{policy: policy, mark: chat.ScanEncrypted}
	case att.Size > policy.MaxSize:
		return scanTry{policy: policy, mark: chat.ScanTooLarge}
	}
	return s.scan(ctx, att)
}

// backfillOutcome is what a try on a stored file leads to: checked,
// blocked, marked as one no scanner may check, or tried again later. A
// file the admin stopped scanning meanwhile stays as it was, due at once
// when scanning is on again.
func (s *Service) backfillOutcome(att chat.Attachment, t scanTry, lease time.Time) (ScanFinish, string) {
	f := ScanFinish{ID: att.ID, Lease: lease, State: chat.AttachmentReady}
	switch {
	case t.mark != chat.ScanNone:
		f.Scan = t.mark
		return f, ""
	case t.err == nil && t.policy.On && t.verdict.Infected:
		f.State, f.Scan, f.Threat = chat.AttachmentBlocked, chat.ScanInfected, Threat(t.verdict.Threat)
		return f, "infected"
	case t.err == nil && t.policy.On:
		f.Scan = chat.ScanClean
		return f, "clean"
	case t.err == nil:
		return f, ""
	}
	next := s.k.Now().Add(backfillRetry.Delay(max(att.ScanAttempts-1, 0)))
	f.Next = &next
	return f, "failed"
}

// finishBackfill stores a try's outcome on a stored file while the lease
// holds; a file the scanner is done with is told to who may see it, and a
// blocked one goes to the audit log.
func (s *Service) finishBackfill(ctx context.Context, att chat.Attachment, t scanTry, lease time.Time) (chat.Attachment, error) {
	f, result := s.backfillOutcome(att, t, lease)
	if result != "" {
		s.scans.results.WithLabelValues(result).Inc()
	}
	if t.err != nil {
		s.k.Logger().WarnContext(ctx, "the malware scanner could not check a stored file", slog.String("attachment", att.ID.String()),
			slog.Int("attempts", att.ScanAttempts), slog.Any("error", t.err))
	}
	var done chat.Attachment
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		var err error
		if done, err = tx.FinishAttachmentBackfill(ctx, f); err != nil {
			if errors.Is(err, chat.ErrNotFound) {
				return batchworker.ErrLeaseLost
			}
			return err
		}
		if f.Scan == chat.ScanNone {
			return nil
		}
		ev, err := scanned(ctx, tx, done)
		if err == nil {
			events.Add(ev)
		}
		return err
	})
	if err != nil || done.State != chat.AttachmentBlocked {
		return done, err
	}
	details := map[string]string{"channelId": done.ChannelID.String(), "uploaderId": done.UploaderID.String(), "stored": "true"}
	if done.Threat != "" {
		details["threat"] = done.Threat
	}
	s.k.Record(ctx, identity.Principal{}, audit.AttachmentBlocked, "attachments/"+done.ID.String(), details)
	return done, nil
}

// tellAdmins tells each admin how many stored files a round blocked, once
// per round (the first file names it), with a link to the settings.
func (s *Service) tellAdmins(ctx context.Context, blocked []uuid.UUID) error {
	admins, err := s.scanner.Admins(ctx)
	if err != nil || len(admins) == 0 {
		return err
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, _ *chat.Events) error {
		for _, admin := range admins {
			err := tx.Notify(ctx, notify.Request{
				ID:         notify.DerivedID(blocked[0], string(SourceStoredFilesBlocked), admin),
				Recipients: []notify.Recipient{{UserID: admin, Source: SourceStoredFilesBlocked}},
				Line:       storedBlockedLine(len(blocked)), Link: "/admin/scanning",
			})
			if err != nil {
				return fmt.Errorf("tell the admins: %w", err)
			}
		}
		return nil
	})
}
