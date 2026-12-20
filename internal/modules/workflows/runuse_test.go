// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// An admin reads the workflows that started the most runs in the last
// hour, each in its channel, with the runs still open; a skipped run is
// not counted, an older one only while open, and a member reads none.
func TestAnAdminReadsTheWorkflowsRunsOfTheLastHour(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	store := &workflowstest.Store{}
	s := workflows.NewService(workflows.Ports{Store: store, Now: func() time.Time { return now }})
	busy, quiet, channel := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	room := workflows.RunLimits{PerHour: 2, AtOnce: 10}
	for _, r := range []workflows.Run{
		{WorkflowID: busy, CreatedAt: now.Add(-time.Minute)},
		{WorkflowID: busy, CreatedAt: now.Add(-2 * time.Minute)},
		{WorkflowID: busy, CreatedAt: now.Add(-3 * time.Minute)}, // skipped: past its 2 an hour
		{WorkflowID: quiet, CreatedAt: now.Add(-2 * time.Hour)},
	} {
		r.ID, r.ChannelID, r.TriggerKey = uuid.NewV7(), channel, uuid.NewV7().String()
		_, _, err := store.InsertRun(t.Context(), r, room)
		if err != nil {
			t.Fatal(err)
		}
	}
	admin := identity.WithPrincipal(context.Background(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin})
	got, err := s.RunUse(admin)
	want := []workflows.RunUse{
		{WorkflowID: busy, ChannelID: channel, LastHour: 2, Open: 2},
		{WorkflowID: quiet, ChannelID: channel, LastHour: 0, Open: 1},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("use %+v, %v", got, err)
	}
	member := identity.WithPrincipal(context.Background(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember})
	_, err = s.RunUse(member)
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
}
