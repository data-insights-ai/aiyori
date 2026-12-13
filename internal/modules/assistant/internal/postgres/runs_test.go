// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

type admins struct {
	ids []uuid.UUID
	err error
}

func (a admins) AdminIDs(context.Context) ([]uuid.UUID, error) { return a.ids, a.err }

// A run's usage goes to the admins and to who asked, never to the
// assistant itself; when the admins cannot be listed the run is still
// recorded, its event only for who asked, and the failure logged.
func TestARunsUsageNeverWaitsForTheAdmins(t *testing.T) {
	admin, ada, helper := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	run := runs.Run{ID: uuid.NewV7(), AssistantID: helper, RequestedBy: ada}
	var log bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&log, nil))

	s := NewStore(nil, WithAdmins(admins{ids: []uuid.UUID{admin, ada}}, logger))
	ev := s.usageChanged(t.Context(), run)
	want := []string{chat.UserTopic(admin), chat.UserTopic(ada)}
	slices.Sort(want)
	if ev.Type != assistant.UsageChanged || ev.ID != run.ID || !slices.Equal(ev.Topics, want) {
		t.Errorf("event %+v", ev)
	}

	s = NewStore(nil, WithAdmins(admins{err: errors.New("down")}, logger))
	ev = s.usageChanged(t.Context(), runs.Run{ID: run.ID, AssistantID: helper, RequestedBy: helper})
	if len(ev.Topics) != 0 || !bytes.Contains(log.Bytes(), []byte("down")) {
		t.Errorf("event %+v, log %q", ev, log.String())
	}
}

// A grant records where its run answers apart from what a revision
// reads: a revision's calendar never reads as its place. A grant without
// draft contexts writes an empty list, not NULL, which the NOT NULL
// column refuses.
func TestAGrantKeepsItsPlaceApartFromWhatARevisionReads(t *testing.T) {
	p := grantParams(uuid.NewV7(), runs.ToolGrant{Place: runs.PlaceCommand, DraftContexts: []string{"calendar"}}, time.Now())
	if !slices.Equal(p.Contexts, []string{"command"}) || !slices.Equal(p.DraftContexts, []string{"calendar"}) {
		t.Errorf("a revision's grant: %v %v", p.Contexts, p.DraftContexts)
	}
	p = grantParams(uuid.NewV7(), runs.ToolGrant{Place: runs.PlaceMentions}, time.Now())
	if p.DraftContexts == nil || placeOf(p.Contexts) != runs.PlaceMentions {
		t.Errorf("a mention's grant: %v %v", p.Contexts, p.DraftContexts)
	}
	if placeOf([]string{"answers"}) != runs.PlaceAnswers {
		t.Error("an answers grant")
	}
	// Whatever else a row holds reads as a mention's, whose answer is held:
	// never private by default.
	for _, unknown := range [][]string{{}, nil, {"answers", "command"}, {"command", "calendar"}, {"somewhere"}, {"calendar"}, {"calendar", "elsewhere"}} {
		if got := placeOf(unknown); got != runs.PlaceMentions {
			t.Errorf("contexts %q read as %q", unknown, got)
		}
	}
}
