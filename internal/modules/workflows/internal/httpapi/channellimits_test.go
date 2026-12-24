// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"net/http"
	"testing"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// ownedChannel is a private channel the caller owns.
type ownedChannel struct{}

func (ownedChannel) Channel(_ context.Context, id uuid.UUID) (chat.ChannelView, error) {
	v := chat.ChannelView{Role: chat.RoleOwner}
	v.ID, v.Kind = id, chat.KindPrivate
	return v, nil
}

func (ownedChannel) OwnerIDs(context.Context, uuid.UUID) ([]uuid.UUID, error) { return nil, nil }

func (ownedChannel) MayCreatePolls(context.Context) error { return nil }

// limitsChange is a change of a channel's limits from version.
func limitsChange(channel types.UUID, version int, values api.WorkflowChannelLimitValues) api.SetChannelWorkflowLimitsRequestObject {
	return api.SetChannelWorkflowLimitsRequestObject{ChannelId: channel, Body: &api.ChannelWorkflowLimitsChange{Version: version, Limits: values}}
}

// A channel's limits answer as the contract says: a value left out stays
// absent, the workspace's and the effective ones are given, and a value
// above the workspace's is 422 naming its field.
func TestAChannelsLimitsAnswerAsTheContractSays(t *testing.T) {
	s := workflows.NewService(workflows.Ports{Store: &workflowstest.Store{}, Chat: ownedChannel{}, Audit: &audittest.Recorder{}})
	h := NewHandlers(s, nil, nil)
	owner := identity.WithPrincipal(context.Background(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember})
	channel := types.UUID(uuid.NewV7())
	read, err := h.GetChannelWorkflowLimits(owner, api.GetChannelWorkflowLimitsRequestObject{ChannelId: channel})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, read)
	got := read.(api.GetChannelWorkflowLimits200JSONResponse)
	if got.Version != 0 || got.Limits.RunsPerHour != nil || got.RetentionDays != nil || got.Effective != defaultLimits || !got.Manageable {
		t.Errorf("before any: %+v", got)
	}
	set, err := h.SetChannelWorkflowLimits(owner, api.SetChannelWorkflowLimitsRequestObject{ChannelId: channel, Body: &api.ChannelWorkflowLimitsChange{
		Version: 0, Limits: api.WorkflowChannelLimitValues{RunsPerHour: new(60)}, RetentionDays: new(7),
	}})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, set)
	now := set.(api.SetChannelWorkflowLimits200JSONResponse)
	if now.Version != 1 || now.Effective.RunsPerHour != 60 || now.Workspace.RunsPerHour != 120 || *now.RetentionDays != 7 ||
		now.Limits.RunsAtOnce != nil || now.UpdatedBy == nil || now.UpdatedAt == nil {
		t.Errorf("set: %+v", now)
	}
	_, err = h.SetChannelWorkflowLimits(owner, limitsChange(channel, 1, api.WorkflowChannelLimitValues{RunsPerHour: new(121)}))
	status, ok := Status(err)
	if !ok || status != http.StatusUnprocessableEntity || !Detail(err) {
		t.Errorf("above the workspace's: %d, %v", status, err)
	}
}
