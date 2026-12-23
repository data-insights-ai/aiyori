// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package transcripts

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// ReceiveEvent takes an event VerifyEvent accepted and returns the answer the tool waits for
// (a URL validation), or queues an import for every feed of the meeting's
// host that takes the meeting and was not refused; a feed whose creator is
// disabled or no longer reads its channel goes instead (Keep). The
// transcript is fetched later with the feed's tokens, never taken from
// the event; a tool set up no more answers ErrBadToken.
func (s *Service) ReceiveEvent(ctx context.Context, tool meetings.Tool, body []byte) ([]byte, error) {
	client, _, secrets, err := s.AppOf(ctx, tool)
	if errors.Is(err, meetings.ErrInvalidInput) {
		return nil, meetings.ErrBadToken
	}
	if err != nil {
		return nil, err
	}
	ev, err := client.Event(secrets.WebhookSecret, body)
	if err != nil || !ev.Ready {
		return ev.Answer, err
	}
	feeds, err := s.Store.FeedsOfUser(ctx, tool, ev.HostID)
	if err != nil {
		return nil, err
	}
	var errs []error
	for _, f := range feeds {
		if f.RefusedAt != nil || !f.Takes(ev.Meeting, ev.Instance) {
			continue
		}
		// A feed whose creator lost access goes instead of importing.
		if err := s.feeds.Keep(ctx, f); err != nil {
			if !errors.Is(err, meetings.ErrFeedOrphaned) {
				errs = append(errs, err)
			}
			continue
		}
		if _, _, err := s.queueImport(ctx, f, ev.Instance, uuid.UUID{}); err != nil {
			errs = append(errs, err)
		}
	}
	return nil, errors.Join(errs...)
}
