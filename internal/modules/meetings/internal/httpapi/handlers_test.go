// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/connections"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/feeds"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/meetingstest"
)

// Each of the module's errors has its status, wrapped or not; only those
// that name a field, a clash or the tool's failure show their text.
func TestTheModulesErrorsMapToTheirStatus(t *testing.T) {
	for err, want := range map[error]int{
		meetings.ErrNotFound: http.StatusNotFound, meetings.ErrForbidden: http.StatusForbidden,
		meetings.ErrInvalidInput: http.StatusUnprocessableEntity, meetings.ErrConflict: http.StatusConflict,
		meetings.ErrBadToken: http.StatusUnauthorized, meetings.ErrUnavailable: http.StatusBadGateway,
	} {
		if got, ok := httpapi.Status(fmt.Errorf("wrapped: %w", err)); !ok || got != want {
			t.Errorf("%v: %d, want %d", err, got, want)
		}
	}
	if _, ok := httpapi.Status(errors.New("other")); ok {
		t.Error("another error has a status")
	}
	if httpapi.Detail(meetings.ErrBadToken) || !httpapi.Detail(meetings.ErrInvalidInput) {
		t.Error("detail")
	}
}

// A person's export lists the channels they connected with the
// transcripts each brought, the calls followed for them with their
// account, never a token; it erases before chat.
func TestThePersonalPartExportsTheFeedsAndCalls(t *testing.T) {
	store := meetingstest.NewStore()
	me, now := uuid.NewV7(), time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	if err := store.PutApp(t.Context(), meetings.App{Tool: meetings.ToolZoom, ClientID: "client"}); err != nil {
		t.Fatal(err)
	}
	f := meetings.Feed{ID: uuid.NewV7(), ChannelID: uuid.NewV7(), Tool: meetings.ToolZoom, Sealed: []byte("tokens"), CreatedBy: me, CreatedAt: now}
	if err := store.InsertFeed(t.Context(), f); err != nil {
		t.Fatal(err)
	}
	// Queued, then claimed, which gives it its message, and imported, as
	// the worker does.
	i := meetings.Import{ID: uuid.NewV7(), FeedID: f.ID, MeetingID: "inst", Status: meetings.ImportPending, NextAttemptAt: &now, CreatedAt: now}
	if _, err := store.InsertImport(t.Context(), i); err != nil {
		t.Fatal(err)
	}
	claimed, ok, err := store.ClaimDueImport(t.Context(), now, now.Add(time.Minute), uuid.NewV7())
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	lease := *claimed.NextAttemptAt
	claimed.Status, claimed.NextAttemptAt = meetings.ImportImported, nil
	if err := store.FinishImport(t.Context(), claimed, lease); err != nil {
		t.Fatal(err)
	}
	c := meetings.FollowedCall{
		ID: uuid.NewV7(), UserID: me, Tool: meetings.ToolGoogle, ChannelID: f.ChannelID, Account: "ada@example.org", Space: "spaces/x",
		CreatedAt: now, FollowUntil: now.Add(time.Hour),
	}
	if _, err := store.InsertCall(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	core := meetings.NewService(meetings.Ports{Store: store})
	part := httpapi.Personal(feeds.NewService(core), connections.NewService(core))
	if part.Stage != module.StageActing {
		t.Error("a feed posts in the person's stead: it erases before chat")
	}
	export := moduletest.Export(t, meetings.ModuleName, part, me)
	got := export.MeetingFeeds
	if len(got) != 1 || uuid.UUID(got[0].ChannelId) != f.ChannelID || len(got[0].Imports) != 1 || got[0].Imports[0].MessageId == nil {
		t.Errorf("exported %+v", got)
	}
	if cs := export.FollowedCalls; len(cs) != 1 || cs[0].Space != "spaces/x" || cs[0].Account != "ada@example.org" {
		t.Errorf("calls %+v", cs)
	}
}

// A deleted person's calls go with their account; the export finds none
// afterwards.
func TestThePersonalPartErasesTheCalls(t *testing.T) {
	store := meetingstest.NewStore()
	bob, other, now := uuid.NewV7(), uuid.NewV7(), time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	if err := store.PutApp(t.Context(), meetings.App{Tool: meetings.ToolGoogle, ClientID: "client"}); err != nil {
		t.Fatal(err)
	}
	for _, person := range []uuid.UUID{bob, other} {
		c := meetings.FollowedCall{
			ID: uuid.NewV7(), UserID: person, Tool: meetings.ToolGoogle, ChannelID: uuid.NewV7(), Account: "a@example.org", Space: "spaces/" + person.String(),
			CreatedAt: now, FollowUntil: now.Add(time.Hour),
		}
		if _, err := store.InsertCall(t.Context(), c); err != nil {
			t.Fatal(err)
		}
	}
	core := meetings.NewService(meetings.Ports{Store: store})
	part := httpapi.Personal(feeds.NewService(core), connections.NewService(core))
	if err := part.Erase(t.Context(), module.Erasure{Person: bob}); err != nil {
		t.Fatal(err)
	}
	if export := moduletest.Export(t, meetings.ModuleName, part, bob); len(export.FollowedCalls) != 0 {
		t.Errorf("left after the erasure: %+v", export)
	}
	if export := moduletest.Export(t, meetings.ModuleName, part, other); len(export.FollowedCalls) != 1 {
		t.Errorf("another person's went too: %+v", export)
	}
}
