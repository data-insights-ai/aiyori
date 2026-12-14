// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package files

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/bds421/rho-kit/observability/v2/promutil"
	"github.com/bds421/rho-kit/resilience/v2/retry"
	"github.com/bds421/rho-kit/runtime/v2/batchworker"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// The scan queue's bounds. A try is leased for scanLease, longer than the
// scanner's own timeout (the scanning module's, at most two minutes), so
// a slow scanner never loses a lease it still works under. scanLanes
// files go to the scanner at once from one api; a round claims at most
// scanBatch. ScanInterval is how often the queue looks for retries
// without a wake-up, and for the scans of other apis' uploads.
const (
	scanLease    = 3 * time.Minute
	scanLanes    = 2
	scanBatch    = 20
	ScanInterval = 30 * time.Second
)

// scanRetry is when a file the scanner could not check is tried again:
// 15 seconds doubling up to 10 minutes, spread, for as long as it waits.
// Whether it waits for ever or is released is the admin's choice
// (ScanPolicy.ReleaseAfter).
var scanRetry = retry.Policy{MaxRetries: -1, BaseDelay: 15 * time.Second, MaxDelay: 10 * time.Minute, Factor: 2, FullJitter: true}

// SourceAttachmentBlocked is the notification that tells an uploader the
// scanner blocked their file (subject attachment).
const SourceAttachmentBlocked notify.Source = "attachmentBlocked"

// blockedLine is what its push says.
var blockedLine = notify.Line{
	"en": "The malware scanner blocked a file you uploaded in {place}",
	"de": "Der Malware-Scanner hat eine von Ihnen hochgeladene Datei in {place} gesperrt",
	"es": "El analizador de malware bloqueó un archivo que usted subió en {place}",
}

// scanQueue is the queue's wake-up and its measures for Prometheus.
type scanQueue struct {
	wakeUp   chan struct{}
	results  *prometheus.CounterVec
	waiting  prometheus.Gauge
	oldest   prometheus.Gauge
	backfill prometheus.Gauge
	// progress is what the admins last heard of the check of stored
	// files (backfill.go).
	progress *backfillProgress
}

func newScanQueue() scanQueue {
	return scanQueue{
		wakeUp: make(chan struct{}, 1),
		results: promutil.MustRegisterOrGet(prometheus.DefaultRegisterer, prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "aiyori_attachment_scans_total",
			Help: "Tries of the malware scanner by result: clean, infected, failed (tried again), released (unscanned, as the admin chose).",
		}, []string{"result"})),
		waiting: promutil.MustRegisterOrGet(prometheus.DefaultRegisterer, prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "aiyori_attachment_scans_waiting",
			Help: "Files waiting for the malware scanner.",
		})),
		oldest: promutil.MustRegisterOrGet(prometheus.DefaultRegisterer, prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "aiyori_attachment_scan_oldest_seconds",
			Help: "How long the file waiting longest for the malware scanner has waited since its upload.",
		})),
		backfill: promutil.MustRegisterOrGet(prometheus.DefaultRegisterer, prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "aiyori_attachment_scans_backfill_waiting",
			Help: "Files stored without a malware scan that wait for their first check, while scanning is on.",
		})),
		progress: &backfillProgress{told: -1},
	}
}

// wake makes the queue look at once; a wake-up already pending is enough.
func (q scanQueue) wake() {
	select {
	case q.wakeUp <- struct{}{}:
	default:
	}
}

// RunScans sends the files waiting for the scanner to it until ctx ends:
// at once when an upload of this api wakes it, else every interval. It
// runs in the api, which alone holds the blob store's key (ADR 0013); the
// scanner reaches the files through the egress rules.
func (s *Service) RunScans(logger *slog.Logger, interval time.Duration) func(context.Context) error {
	return func(ctx context.Context) error {
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for {
			for {
				n, err := s.DrainScans(ctx)
				if err != nil {
					logger.LogAttrs(ctx, slog.LevelError, "attachment scans failed", slog.Any("error", err))
				}
				if err != nil || n == 0 {
					break
				}
			}
			if err := s.measureScans(ctx); err != nil {
				logger.LogAttrs(ctx, slog.LevelWarn, "attachment scan backlog unknown", slog.Any("error", err))
			}
			select {
			case <-ctx.Done():
				return nil
			case <-tick.C:
			case <-s.scans.wakeUp:
			}
		}
	}
}

// DrainScans is one round: scanLanes lanes each claim one due file at a
// time with a lease for one try (rho-kit's batchworker.DrainLeased), so
// two apis never scan the same file at once. It returns how many it
// claimed.
func (s *Service) DrainScans(ctx context.Context) (int, error) {
	var (
		mu    sync.Mutex
		total int
		errs  []error
		lanes sync.WaitGroup
	)
	lease := batchworker.Lease{Duration: scanLease, Batch: scanBatch / scanLanes, Now: s.k.Now}
	for range scanLanes {
		lanes.Go(func() {
			n, err := batchworker.DrainLeased(ctx, lease, s.claimScan, s.scan, s.finishScan)
			mu.Lock()
			defer mu.Unlock()
			total += n
			errs = append(errs, err)
		})
	}
	lanes.Wait()
	if total == 0 {
		// Only once no new upload waits: those always go first.
		n, err := s.drainBackfill(ctx)
		total += n
		errs = append(errs, err)
	}
	return total, errors.Join(errs...)
}

func (s *Service) claimScan(ctx context.Context, now, until time.Time) (chat.Attachment, bool, error) {
	return s.store.ClaimAttachmentScan(ctx, now, until)
}

// scanTry is one try's result: the policy it ran under, and the verdict
// or why there is none.
type scanTry struct {
	policy  ScanPolicy
	verdict Verdict
	err     error
	// mark is what a stored file no scanner may check is marked with
	// (backfill.go), without a try.
	mark chat.Scan
}

// scan sends a claimed file to the scanner, unless the admin turned
// scanning off meanwhile. The whole try, the read from storage included,
// ends with the policy's timeout, well inside the lease: a read that
// stalls is closed then, which ends a blocked Read as well.
func (s *Service) scan(ctx context.Context, att chat.Attachment) scanTry {
	policy, err := s.scanPolicy(ctx)
	if err != nil || !policy.On {
		return scanTry{policy: policy, err: err}
	}
	timeout := policy.Timeout
	if timeout <= 0 || timeout > scanLease-time.Minute {
		timeout = scanLease - time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	body, _, err := s.k.Blobs().Get(ctx, att.BlobKey())
	if err != nil {
		return scanTry{policy: policy, err: fmt.Errorf("read the file: %w", err)}
	}
	var once sync.Once
	closeBody := func() { once.Do(func() { _ = body.Close() }) } // only read
	defer closeBody()
	stop := context.AfterFunc(ctx, closeBody)
	defer stop()
	v, err := s.scanner.Scan(ctx, ScanFile{ID: att.ID, Name: att.Name, ContentType: att.ContentType, Size: att.Size, Body: body})
	if err == nil && ctx.Err() != nil {
		err = fmt.Errorf("the try took over %s: %w", timeout, ctx.Err())
	}
	return scanTry{policy: policy, verdict: v, err: err}
}

// outcome is what a try leads to: the file checked, blocked, released
// unscanned (the scanner was turned off, or could not check it within the
// admin's ReleaseAfter), or tried again after scanRetry's wait.
func (s *Service) outcome(att chat.Attachment, t scanTry, lease time.Time) (ScanFinish, string) {
	f := ScanFinish{ID: att.ID, Lease: lease}
	now := s.k.Now()
	switch {
	case t.err == nil && t.policy.On && t.verdict.Infected:
		f.State, f.Scan, f.Threat = chat.AttachmentBlocked, chat.ScanInfected, Threat(t.verdict.Threat)
		return f, "infected"
	case t.err == nil && t.policy.On:
		f.State, f.Scan = chat.AttachmentReady, chat.ScanClean
		return f, "clean"
	case t.err == nil, t.policy.ReleaseAfter > 0 && now.Sub(att.CreatedAt) >= t.policy.ReleaseAfter:
		f.State, f.Scan = chat.AttachmentReady, chat.ScanUnavailable
		return f, "released"
	}
	next := now.Add(scanRetry.Delay(max(att.ScanAttempts-1, 0)))
	f.State, f.Scan, f.Next = chat.AttachmentScanning, chat.ScanPending, &next
	return f, "failed"
}

// finishScan stores a try's outcome while the lease holds. A file found
// clean gets its thumbnail first, so the readers its event sends to
// refetch see it; Thumbnail serves it only once the file is ready. A file that changed state is told to who may see it;
// a blocked one also to its uploader as a notification, and it and a
// release go to the audit log.
func (s *Service) finishScan(ctx context.Context, att chat.Attachment, t scanTry, lease time.Time) error {
	f, result := s.outcome(att, t, lease)
	s.scans.results.WithLabelValues(result).Inc()
	if t.err != nil {
		s.k.Logger().WarnContext(ctx, "the malware scanner could not check a file", slog.String("attachment", att.ID.String()),
			slog.Int("attempts", att.ScanAttempts), slog.String("result", result), slog.Any("error", t.err))
	}
	if f.Scan == chat.ScanClean && att.Inline() {
		s.thumbnail(ctx, att)
	}
	var done chat.Attachment
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		var err error
		done, err = tx.FinishAttachmentScan(ctx, f)
		switch {
		case errors.Is(err, chat.ErrNotFound):
			return batchworker.ErrLeaseLost
		case err != nil || f.Scan == chat.ScanPending:
			return err
		}
		ev, err := scanned(ctx, tx, done)
		if err != nil {
			return err
		}
		events.Add(ev)
		if done.State != chat.AttachmentBlocked {
			return nil
		}
		return tx.Notify(ctx, notify.Request{
			ID: notify.DerivedID(done.ID, string(SourceAttachmentBlocked), done.UploaderID), ChannelID: done.ChannelID,
			MessageID: done.MessageID, ThreadRootID: ev.ThreadRootID,
			Recipients: []notify.Recipient{{UserID: done.UploaderID, Source: SourceAttachmentBlocked}},
			Subject:    notify.Subject{Kind: "attachment", ID: done.ID}, Line: blockedLine,
		})
	})
	if err != nil {
		return err
	}
	details := map[string]string{"channelId": done.ChannelID.String(), "uploaderId": done.UploaderID.String()}
	switch f.Scan {
	case chat.ScanInfected:
		if f.Threat != "" {
			details["threat"] = f.Threat
		}
		s.k.Record(ctx, identity.Principal{}, audit.AttachmentBlocked, "attachments/"+done.ID.String(), details)
	case chat.ScanUnavailable:
		s.k.Record(ctx, identity.Principal{}, audit.AttachmentReleased, "attachments/"+done.ID.String(), details)
	}
	return nil
}

// scanned is the event of a file the scanner is done with: on its
// channel when a message holds it, so its readers refetch the message,
// else to its uploader alone, whose composer holds it.
func scanned(ctx context.Context, tx Store, att chat.Attachment) (chat.Event, error) {
	if !att.Attached() {
		return chat.Event{Type: chat.AttachmentScanned, Topic: chat.UserTopic(att.UploaderID), ChannelID: att.ChannelID, AttachmentID: att.ID}, nil
	}
	m, err := tx.MessageByID(ctx, att.MessageID)
	if err != nil {
		return chat.Event{}, err
	}
	ev := chat.ChannelEvent(chat.AttachmentScanned, att.ChannelID)
	ev.MessageID, ev.ThreadRootID, ev.AttachmentID = att.MessageID, m.ThreadRootID, att.ID
	return ev, nil
}

// measureScans sets the backlog's measures, which the alerts watch
// (deploy/compose/prometheus/rules.tmpl.yml, AttachmentScansWaiting).
func (s *Service) measureScans(ctx context.Context) error {
	now := s.k.Now()
	waiting, oldest, err := s.store.AttachmentScanBacklog(ctx, now)
	if err != nil {
		return err
	}
	s.scans.waiting.Set(float64(waiting))
	s.scans.oldest.Set(max(now.Sub(oldest), 0).Seconds())
	policy, err := s.scanPolicy(ctx)
	if err != nil || !policy.On {
		s.scans.backfill.Set(0)
		return err
	}
	stored, err := s.store.AttachmentBackfillWaiting(ctx)
	if err != nil {
		return err
	}
	s.scans.backfill.Set(float64(stored))
	return nil
}

// Threat is a scanner's name for what it found as Aiyori keeps it: one
// line of printable characters, at most chat.MaxThreat. It comes from
// outside and is shown to people and in the audit log.
func Threat(raw string) string {
	out := make([]rune, 0, len(raw))
	for _, r := range raw {
		if len(out) == chat.MaxThreat {
			break
		}
		// Format characters (bidi overrides, zero-width) are printable but
		// would reorder or hide what people read.
		if unicode.IsPrint(r) && !unicode.Is(unicode.Cf, r) {
			out = append(out, r)
		}
	}
	return strings.TrimSpace(string(out))
}
