// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/connections"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/feeds"
)

// Personal is the module's part of a person's data: the channels they
// connected to a meeting tool, in the export as meetingFeeds with the
// transcripts each brought, and the calls they started in a channel
// whose transcripts still come in (followedCalls). Their Google
// connections are the connectors module's part. A feed reads the
// person's account at the tool and posts in their stead, so it goes
// before the core's chat (StageActing), revoked at the tool: nothing is
// imported for them afterwards.
func Personal(s *feeds.Service, c *connections.Service) module.Personal {
	return module.Personal{
		Stage: module.StageActing,
		Erase: func(ctx context.Context, e module.Erasure) error {
			return errors.Join(s.RemoveFeedsOf(ctx, e.Person), c.Store.DeleteCallsOf(ctx, e.Person))
		},
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			feeds, err := s.FeedsOf(ctx, me)
			if err != nil {
				return nil, err
			}
			followed, err := c.Store.CallsOf(ctx, me)
			return func(w module.ExportWriter) {
				w.Items("meetingFeeds", module.All(feeds, exported))
				w.Items("followedCalls", module.All(followed, exportedCall))
			}, err
		},
	}
}

// exported is a feed with the transcripts it brought, by the message that
// holds each.
func exported(f feeds.FeedImports) api.ExportedMeetingFeed {
	out := api.ExportedMeetingFeed{
		ChannelId: types.UUID(f.Feed.ChannelID), Tool: api.MeetingToolName(f.Feed.Tool), ConnectedAt: f.Feed.CreatedAt.UTC(),
		Imports: make([]api.ExportedMeetingImport, len(f.Imports)),
	}
	if f.Feed.MeetingID != "" {
		out.MeetingId = new(f.Feed.MeetingID)
	}
	for n, i := range f.Imports {
		out.Imports[n] = api.ExportedMeetingImport{MeetingId: i.MeetingID, Status: api.MeetingImportStatus(i.Status), CreatedAt: i.CreatedAt.UTC()}
		if i.Status == meetings.ImportImported {
			out.Imports[n].MessageId = new(types.UUID(i.MessageID))
		}
	}
	return out
}

// exportedCall is a call followed for its transcripts.
func exportedCall(f meetings.FollowedCall) api.ExportedFollowedCall {
	return api.ExportedFollowedCall{
		ChannelId: types.UUID(f.ChannelID), Account: f.Account, Space: f.Space, Title: f.Title, StartedAt: f.CreatedAt.UTC(), FollowedUntil: f.FollowUntil.UTC(),
	}
}
