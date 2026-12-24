// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package history_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/history"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// workspace is one workspace workflow, which an admin manages.
type workspace struct{ w workflows.Workflow }

func (d workspace) Access(context.Context, uuid.UUID) (workflows.Workflow, identity.Principal, bool, error) {
	return d.w, identity.Principal{Role: identity.RoleAdmin}, true, nil
}

func (d workspace) AccessRuns(ctx context.Context, id, _ uuid.UUID) (workflows.Workflow, identity.Principal, bool, error) {
	return d.Access(ctx, id)
}

func (workspace) Effective(context.Context) (workflows.Policy, error) { return workflows.Policy{}, nil }

// reads are the channels the caller reads.
type reads map[uuid.UUID]bool

func (r reads) Channel(_ context.Context, id uuid.UUID) (chat.ChannelView, error) {
	if !r[id] {
		return chat.ChannelView{}, chat.ErrNotFound
	}
	return chat.ChannelView{}, nil
}

func (reads) Message(context.Context, uuid.UUID) (chat.MessageView, error) {
	return chat.MessageView{}, chat.ErrNotFound
}

// An admin's list of a workspace workflow's runs in every channel leaves
// out those of a channel they do not read.
func TestTheListKeepsAChannelsPrivacy(t *testing.T) {
	ctx, store := context.Background(), &workflowstest.Store{}
	w := workflows.Workflow{ID: uuid.NewV7(), Scope: workflows.ScopeWorkspace, Version: 1}
	open, closed := uuid.NewV7(), uuid.NewV7()
	for _, channel := range []uuid.UUID{open, closed} {
		run := workflows.Run{
			ID: uuid.NewV7(), WorkflowID: w.ID, ChannelID: channel, Version: 1, State: workflows.RunRunning,
			TriggerKey: channel.String(), CreatedAt: time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC),
		}
		_, added, err := store.InsertRun(ctx, run, workflows.RunLimits{PerHour: 10, AtOnce: 10})
		if err != nil || !added {
			t.Fatal(added, err)
		}
	}
	s := history.Service{Store: store, Definitions: workspace{w}, Chat: reads{open: true}}
	list, _, err := s.List(ctx, w.ID, uuid.UUID{}, 10)
	if err != nil || len(list) != 1 || list[0].ChannelID != open {
		t.Errorf("%+v, %v; want the run of the channel they read", list, err)
	}
}
