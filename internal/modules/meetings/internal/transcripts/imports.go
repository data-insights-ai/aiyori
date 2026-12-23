// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package transcripts

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/runtime/v2/batchworker"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// The worker's bounds: a claim leases one import for its attempt, which
// calls the tool up to four times (30 seconds each at most, the egress
// client's Meetings) and posts the transcript; a call claims at most
// importBatch.
const (
	lease       = 3 * time.Minute
	importBatch = 5
)

// ImportDue imports up to importBatch due transcripts and returns how many
// it took. Each is claimed alone, with a lease for one attempt
// (batchworker.DrainLeased), so two api instances never import the same.
func (s *Service) ImportDue(ctx context.Context) (int, error) {
	claim := func(ctx context.Context, now, until time.Time) (meetings.Import, bool, error) {
		return s.Store.ClaimDueImport(ctx, now, until, rootID())
	}
	return batchworker.DrainLeased(ctx, batchworker.Lease{Duration: lease, Batch: importBatch, Now: s.Now}, claim, s.importOnce, s.finishImport)
}

// finishImport stores the outcome while the lease holds; when it ran out
// and another worker took the import, that worker's outcome counts.
func (s *Service) finishImport(ctx context.Context, _ meetings.Import, out meetings.Import, until time.Time) error {
	out.UpdatedAt = s.Now()
	return s.Emit(ctx, meetings.ImportUpdated(out), func(ctx context.Context, tx meetings.Store) error { return tx.FinishImport(ctx, out, until) })
}

// importOnce fetches the transcript with the feed's tokens, posts it as
// the feed's account and wakes the feed's assistant to summarize it.
func (s *Service) importOnce(ctx context.Context, i meetings.Import) meetings.Import {
	f, err := s.Store.Feed(ctx, i.FeedID)
	if err == nil {
		err = s.feeds.Keep(ctx, f)
	}
	if err != nil {
		return s.importOutcome(i, err)
	}
	t, err := s.transcriptOf(ctx, f, i)
	if err != nil {
		return s.importOutcome(i, err)
	}
	text, err := transcriptText(t.VTT)
	if err != nil {
		return s.importOutcome(i, err)
	}
	d := destination{
		ChannelID: f.ChannelID, AccountID: f.AccountID, AssistantID: f.AssistantID, For: f.CreatedBy, KeyID: cmp.Or(i.KeyID, f.AssistantKeyID), ItemID: i.ID,
	}
	posted, summarized := s.publish(ctx, d, i.MessageID, t, text)
	i = s.importOutcome(i, posted)
	if posted == nil && summarized != nil {
		i.Error = notSummarized
	}
	return i
}

// notSummarized is an imported transcript's error when its assistant was
// not woken.
const notSummarized = "the assistant was not asked to summarize"

// destination is where a transcript goes: the channel, the account that
// posts it, and the assistant, if any, that summarizes it for whom and
// with which key; ItemID is the import, which the wake names.
type destination struct {
	ChannelID, AccountID    uuid.UUID
	AssistantID, For, KeyID uuid.UUID
	ItemID                  uuid.UUID
}

// publish posts the transcript's text at root as d says and wakes its
// assistant; posted is why it was not posted, summarized why the
// assistant was not woken.
func (s *Service) publish(ctx context.Context, d destination, root uuid.UUID, t meetings.Transcript, text string) (posted, summarized error) {
	parts := transcriptParts(text)
	if len(parts) == 0 {
		return meetings.ErrNoTranscript, nil
	}
	if err := s.postTranscript(ctx, d, root, t, text, parts); err != nil {
		return err, nil
	}
	return nil, s.askSummary(ctx, d, root, len(parts))
}

// transcriptOf fetches the transcript of i with f's tokens, checked on
// what the tool answers: an instance's UUID asked for by hand cannot reach
// past the feed's meeting, and an occurrence asked for twice (by the
// meeting's ID and by its UUID) is imported once. A refused grant marks
// the feed refused.
func (s *Service) transcriptOf(ctx context.Context, f meetings.Feed, i meetings.Import) (meetings.Transcript, error) {
	if f.RefusedAt != nil {
		return meetings.Transcript{}, meetings.ErrGrantRefused
	}
	client, a, secrets, err := s.AppOf(ctx, f.Tool)
	if err != nil {
		return meetings.Transcript{}, err
	}
	access, err := s.feeds.AccessToken(ctx, f, client, meetings.CredentialsOf(a, secrets))
	var t meetings.Transcript
	if err == nil {
		t, err = client.Transcript(ctx, access, i.MeetingID)
	}
	if errors.Is(err, meetings.ErrGrantRefused) {
		s.feeds.Refuse(ctx, f)
	}
	if err != nil {
		return meetings.Transcript{}, err
	}
	if !f.Takes(t.Meeting, t.Instance) {
		return meetings.Transcript{}, meetings.ErrOtherMeeting
	}
	if t.Instance != "" {
		if err := s.Store.SetImportInstance(ctx, i.ID, t.Instance); err != nil {
			return meetings.Transcript{}, err
		}
	}
	return t, nil
}

// postTranscript posts the transcript in a thread of its own, as the
// destination's account: the first message names the meeting and carries the
// transcript as a text file, the replies hold its text as literal parts,
// which search and assistants read. Every id comes from root, so a retry
// posts each once.
func (s *Service) postTranscript(ctx context.Context, d destination, root uuid.UUID, t meetings.Transcript, text string, parts []string) error {
	as := meetings.AsAccount(ctx, d.AccountID)
	file, err := s.Chat.Upload(as, d.ChannelID, chat.Upload{
		Name:        "transcript-" + t.Start.UTC().Format("2006-01-02") + ".txt",
		ContentType: "text/plain; charset=utf-8",
		Body:        strings.NewReader(text),
	})
	if err != nil {
		return err
	}
	head := chat.NewMessage{ID: root, Markdown: transcriptHeader(t), AttachmentIDs: []uuid.UUID{file.ID}}
	if _, err := s.Chat.Post(as, d.ChannelID, head); err != nil {
		return err
	}
	for n, part := range parts {
		if _, err := s.Chat.Post(as, d.ChannelID, chat.NewMessage{ID: partID(root, n+1), Markdown: part, ThreadRootID: root}); err != nil {
			return err
		}
	}
	return nil
}

// askSummary wakes the destination's assistant in the transcript's
// thread, for the person the transcript came through, paid on the
// channel side as their mention would be; none asks nobody. The run keeps
// the destination's key and does no more than it may (ADR 0009).
func (s *Service) askSummary(ctx context.Context, d destination, root uuid.UUID, parts int) error {
	if d.AssistantID == (uuid.UUID{}) {
		return nil
	}
	return s.Chat.WakeAssistant(ctx, wake.Request{
		ReplyID: partID(root, parts+1), AssistantID: d.AssistantID, For: d.For, KeyID: d.KeyID, ChannelID: d.ChannelID,
		ThreadRootID: root, Asked: chat.AskedByMention, Wake: wakes.Wake{Kind: wakes.WakeMeeting, ItemID: d.ItemID},
	})
}

// importOutcome records an attempt of a feed's import.
func (s *Service) importOutcome(i meetings.Import, err error) meetings.Import {
	i.Status, i.NextAttemptAt, i.Error = s.outcome(i.Attempts, err)
	return i
}

// outcome is where an import stands after its attempts'th attempt ended
// with err: imported, retried later with backoff unless err is settled,
// failed for good, or skipped when its feed, call or channel is gone.
func (s *Service) outcome(attempts int, err error) (meetings.ImportStatus, *time.Time, string) {
	switch {
	case err == nil:
		return meetings.ImportImported, nil, ""
	case errors.Is(err, meetings.ErrFeedOrphaned):
		return meetings.ImportSkipped, nil, "the person who connected the feed no longer reads the channel"
	case meetings.IsNotConnected(err):
		return meetings.ImportSkipped, nil, "the person who started the call is no longer connected"
	case errors.Is(err, meetings.ErrConflict):
		return meetings.ImportSkipped, nil, "the meeting's transcript is here already"
	case errors.Is(err, meetings.ErrNotFound), meetings.NotReadable(err):
		return meetings.ImportSkipped, nil, "the feed, the call or the channel is gone"
	case !settled(err) && attempts <= s.Retry.MaxRetries:
		next := s.Now().Add(s.Retry.Delay(attempts - 1))
		return meetings.ImportPending, &next, importFailure(err)
	default:
		return meetings.ImportFailed, nil, importFailure(err)
	}
}

// settled reports whether another attempt would end with err too: the tool,
// the chat or the egress rules refused. Anything else passes, such as a
// tool that does not answer or a database that restarts.
func settled(err error) bool {
	if errors.Is(err, meetings.ErrUnavailable) || errors.Is(err, meetings.ErrTranscriptPending) {
		return false
	}
	for _, refusal := range []error{
		meetings.ErrNoTranscript, meetings.ErrOtherMeeting, meetings.ErrGrantRefused, meetings.ErrInvalidInput, egress.ErrBlocked,
		chat.ErrInvalidInput, chat.ErrConflict, chat.ErrEncrypted, chat.ErrNotPoster, chat.ErrTooLarge,
	} {
		if errors.Is(err, refusal) {
			return true
		}
	}
	return false
}

// importFailure says what went wrong without content.
func importFailure(err error) string {
	switch {
	case errors.Is(err, meetings.ErrTranscriptPending):
		return "the transcript is not ready yet"
	case errors.Is(err, meetings.ErrNoTranscript):
		return "the meeting is not the account's or has no transcript"
	case errors.Is(err, meetings.ErrOtherMeeting):
		return "the meeting is not the one the feed takes"
	case errors.Is(err, meetings.ErrGrantRefused):
		return "the meeting tool refused the connection; connect the channel again"
	case errors.Is(err, egress.ErrBlocked):
		return "address refused by the egress rules"
	case errors.Is(err, meetings.ErrInvalidInput):
		return "the meeting tool is not set up"
	case errors.Is(err, meetings.ErrUnavailable), errors.Is(err, context.DeadlineExceeded):
		return "the meeting tool did not answer"
	}
	return fmt.Sprintf("the transcript could not be posted (%s)", errorKind(err))
}

// errorKind names a chat refusal without its text.
func errorKind(err error) string {
	switch {
	case errors.Is(err, chat.ErrInvalidInput):
		return "refused by the chat"
	case errors.Is(err, chat.ErrEncrypted):
		return "encrypted channel"
	case errors.Is(err, chat.ErrNotPoster):
		return "an announcement channel the account does not post in"
	}
	return "internal error"
}

// rootID is a new transcript's first message id: a UUIDv7 whose last two
// bytes are free for the ids of its replies and its answer (partID), so
// they sort after it in its thread.
func rootID() uuid.UUID {
	id := uuid.NewV7()
	id[14], id[15] = 0, 0
	return id
}

// partID is the id of the n-th message after root in its thread.
func partID(root uuid.UUID, n int) uuid.UUID {
	root[14], root[15] = byte(n>>8), byte(n) //nolint:gosec // n stays below 65536: a transcript is at most 4 MiB
	return root
}
