// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package transcripts

import (
	"context"
	"fmt"
	"regexp"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/feeds"
)

// Imports lists a feed's imports, newest first, for the channel's
// owners and admins.
func (s *Service) Imports(ctx context.Context, feedID, before uuid.UUID, limit int) (chat.Page[meetings.Import], error) {
	if _, err := s.feeds.Manage(ctx, feedID); err != nil {
		return chat.Page[meetings.Import]{}, err
	}
	return chat.Paginate(before, limit, func(before uuid.UUID, n int) ([]meetings.Import, error) {
		return s.Store.Imports(ctx, feedID, before, n)
	}, func(i meetings.Import) uuid.UUID { return i.ID })
}

// ImportMeeting queues the transcript of one of the feed's account's
// meetings, by its ID or an instance's UUID: one whose event did not
// arrive or that was held before the channel was connected. It reads the
// account of the person who connected the feed with their sign-in, so
// only they ask for one, and only a meeting the feed takes; an instance's
// UUID is checked on what the tool answers (importOnce). The key it asks
// with is kept: the summary runs with it (askSummary). A meeting asked
// for before returns that import, queued again when it did not work out.
func (s *Service) ImportMeeting(ctx context.Context, feedID uuid.UUID, meeting string) (meetings.Import, error) {
	f, err := s.feeds.Manage(ctx, feedID)
	if err != nil {
		return meetings.Import{}, err
	}
	if !feeds.ConnectedBy(ctx, f) {
		return meetings.Import{}, fmt.Errorf("%w: only the person who connected the feed imports its meetings", meetings.ErrForbidden)
	}
	if !meetings.MeetingRef.MatchString(meeting) {
		return meetings.Import{}, meetings.Invalid("meetingId", "a meeting's ID or an instance's UUID")
	}
	if meetingNumber.MatchString(meeting) && !f.Takes(meeting, "") {
		return meetings.Import{}, meetings.Invalid("meetingId", "the meeting the feed is limited to")
	}
	i, fresh, err := s.queueImport(ctx, f, meeting, feeds.CallerKey(ctx))
	if err != nil || fresh {
		return i, err
	}
	return s.askAgain(ctx, i, feeds.CallerKey(ctx))
}

// queueImport stores a pending import of meeting for f, asked for with
// key (zero for a browser session or an event), and wakes the worker; for
// a meeting the feed asked for before it returns that import, not fresh.
func (s *Service) queueImport(ctx context.Context, f meetings.Feed, meeting string, key uuid.UUID) (i meetings.Import, fresh bool, err error) {
	now := s.Now()
	i = meetings.Import{
		ID: uuid.NewV7(), FeedID: f.ID, ChannelID: f.ChannelID, MeetingID: meeting, KeyID: key, Status: meetings.ImportPending,
		NextAttemptAt: &now, CreatedAt: now, UpdatedAt: now,
	}
	err = s.Store.InTx(ctx, func(ctx context.Context, tx meetings.Store) error {
		var err error
		if fresh, err = tx.InsertImport(ctx, i); err != nil {
			return err
		}
		if !fresh {
			i, err = tx.ImportOf(ctx, f.ID, meeting)
			return err
		}
		return tx.Emit(ctx, meetings.ImportUpdated(i))
	})
	if err != nil {
		return meetings.Import{}, false, err
	}
	if fresh {
		s.Wake()
	}
	return i, fresh, nil
}

// askAgain queues i again for key, asked for by hand, when it ended with an
// error, and returns it as stored.
func (s *Service) askAgain(ctx context.Context, i meetings.Import, key uuid.UUID) (meetings.Import, error) {
	var again bool
	err := s.Store.InTx(ctx, func(ctx context.Context, tx meetings.Store) error {
		var err error
		if again, err = tx.RequeueImport(ctx, i.ID, key, s.Now()); err != nil || !again {
			return err
		}
		if i, err = tx.ImportOf(ctx, i.FeedID, i.MeetingID); err != nil {
			return err
		}
		return tx.Emit(ctx, meetings.ImportUpdated(i))
	})
	if err == nil && again {
		s.Wake()
	}
	return i, err
}

// meetingNumber is a meeting's ID, as opposed to an instance's UUID.
var meetingNumber = regexp.MustCompile(`^[0-9]+$`)
