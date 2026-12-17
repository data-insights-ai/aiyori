// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package contract is what every store of chat's ports holds: chattest's
// fake in its unit test and the postgres store in its integration test,
// so the fake cannot drift from the real store. A sub-package of
// chattest, which is at its size limit.
package contract

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/acknowledging"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/grouplinks"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/chat/importing"
	"github.com/data-insights-ai/aiyori/internal/chat/labels"
	"github.com/data-insights-ai/aiyori/internal/chat/observing"
	"github.com/data-insights-ai/aiyori/internal/chat/organizing"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/relayed"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/chat/sidebar"
	"github.com/data-insights-ai/aiyori/internal/chat/statistics"
)

// Store is every port of chat one store implements, as the fake and the
// postgres store both do.
type Store interface {
	channels.Store
	reading.Store
	answers.Store
	history.Store
	reactions.Store
	acknowledging.Store
	files.Store
	records.Store
	organizing.Store
	sidebar.Store
	statistics.Store
	forms.Store
	relayed.Store
	observing.Store
	changes.Store
	presence.Store
	grouplinks.Store
	labels.Store
	search.Store
	importing.Store
}

// cases are a part's contract: each case runs on an empty store.
type cases []struct {
	name string
	run  func(t *testing.T, s Store)
}

// Stores are one empty database's store as the api and as the work role
// log in: what only the work role may do runs on Work. The
// fake is both.
type Stores struct {
	API, Work Store
}

// Run runs every part's contract; open returns empty stores.
func Run(t *testing.T, open func(t *testing.T) Stores) {
	for _, part := range []struct {
		name  string
		cases cases
	}{
		{"channels", channelsCases},
		{"messages", messagesCases},
		{"reading", readingCases},
		{"answers", answersCases},
		{"history", historyCases},
		{"reactions", reactionsCases},
		{"acknowledging", acknowledgingCases},
		{"files", filesCases},
		{"holds", holdsCases},
		{"retention", retentionCases},
		{"visitor", visitorCases},
		{"organizing", organizingCases},
		{"sidebar", sidebarCases},
		{"statistics", statisticsCases},
		{"interactions", interactionsCases},
		{"relayed", relayedCases},
		{"observing", observingCases},
		{"changes", changesCases},
		{"presence", presenceCases},
		{"grouplinks", grouplinksCases},
		{"labels", labelsCases},
		{"search", searchCases},
		{"importing", importingCases},
	} {
		t.Run(part.name, func(t *testing.T) {
			for _, c := range part.cases {
				t.Run(c.name, func(t *testing.T) { c.run(t, open(t).API) })
			}
		})
	}
	for _, part := range []struct {
		name  string
		cases workCases
	}{
		{"search", searchWorkCases},
	} {
		t.Run(part.name, func(t *testing.T) {
			for _, c := range part.cases {
				t.Run(c.name, func(t *testing.T) { c.run(t, open(t)) })
			}
		})
	}
}

// at is a time the database keeps exactly: microseconds, UTC.
func at(minute int) time.Time { return time.Date(2026, 12, 1, 9, minute, 0, 0, time.UTC) }

// channel stores a channel of kind, created by owner at minute, with
// owner as its owner.
func channel(t *testing.T, s Store, kind chat.Kind, name string, owner uuid.UUID, minute int) chat.Channel {
	t.Helper()
	c := chat.Channel{ID: uuid.NewV7(), Kind: kind, Name: name, CreatedBy: owner, CreatedAt: at(minute)}
	if kind == chat.KindDirect {
		c.Name, c.DirectKey = "", name
	}
	if err := s.InsertChannel(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	join(t, s, c.ID, owner, chat.RoleOwner, minute)
	got, err := s.ChannelByID(t.Context(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// join makes userID a member with role at minute.
func join(t *testing.T, s Store, channelID, userID uuid.UUID, role chat.Role, minute int) {
	t.Helper()
	if err := s.InsertMember(t.Context(), chat.Member{ChannelID: channelID, UserID: userID, Role: role, JoinedAt: at(minute)}); err != nil {
		t.Fatal(err)
	}
}

// channelIDs are the ids of the channels, in their order.
func channelIDs[T any](items []T, id func(T) uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, len(items))
	for i, c := range items {
		out[i] = id(c)
	}
	return out
}

func viewID(v chat.ChannelView) uuid.UUID { return v.ID }
func chanID(c chat.Channel) uuid.UUID     { return c.ID }

// must returns v, failing the test on err.
func must[T any](v T, err error) func(t *testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}
