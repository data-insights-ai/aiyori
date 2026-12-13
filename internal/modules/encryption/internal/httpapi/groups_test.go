// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/encryptiontest"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/mlsgroups"
)

// startGroup starts the channel's group from device and posts its first
// commit, which it returns.
func startGroup(t *testing.T, handlers *httpapi.Handlers, ctx context.Context, channelID, device uuid.UUID) api.PostCommitJSONRequestBody {
	t.Helper()
	channel := api.ChannelId(channelID)
	start := &api.CreateEncryptionGroupJSONRequestBody{DeviceId: types.UUID(device), GroupInfo: encryptiontest.GroupInfo(channelID, 0)}
	created, err := handlers.CreateEncryptionGroup(ctx, api.CreateEncryptionGroupRequestObject{ChannelId: channel, Body: start})
	apitest.Answer(t, created)
	if err != nil {
		t.Fatal(err)
	}
	post := api.PostCommitJSONRequestBody{
		DeviceId: types.UUID(device), Commit: encryptiontest.Commit(channelID, 0, false), GroupInfo: encryptiontest.GroupInfo(channelID, 1),
	}
	posted, err := handlers.PostCommit(ctx, api.PostCommitRequestObject{ChannelId: channel, Body: &post})
	apitest.Answer(t, posted)
	if err != nil {
		t.Fatal(err)
	}
	return post
}

// A report alone answers the group's epoch unchanged, a skipped commit is
// listed with the group, commits carry their GroupInfo, and a reset
// answers the new generation's epoch.
func TestSkipAndResetThroughTheAPI(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	handlers := httpapi.NewHandlers(h.Account, h.Devices, h.Groups)
	ada := h.SetUp()
	phone := h.Device(ada)
	c := h.Encrypted(ada)
	channel := api.ChannelId(c.ID)
	post := startGroup(t, handlers, ada.Ctx, c.ID, phone.ID)
	list, err := handlers.ListCommits(ada.Ctx, api.ListCommitsRequestObject{ChannelId: channel})
	apitest.Answer(t, list)
	if items := list.(api.ListCommits200JSONResponse).Items; err != nil || len(items) != 1 || string(items[0].GroupInfo) != string(post.GroupInfo) {
		t.Errorf("commits: %+v, %v", list, err)
	}
	report := &api.SkipCommitJSONRequestBody{DeviceId: types.UUID(phone.ID)}
	skipped, err := handlers.SkipCommit(ada.Ctx, api.SkipCommitRequestObject{ChannelId: channel, Epoch: 0, Body: report})
	apitest.Answer(t, skipped)
	if err != nil || skipped.(api.SkipCommit200JSONResponse).Epoch != 1 {
		t.Fatalf("report: %+v, %v", skipped, err)
	}
	// A quorum of other members is the groups part's; here the skip is stored.
	skip := mlsgroups.Skip{ID: uuid.NewV7(), ChannelID: c.ID, UserID: ada.ID, DeviceID: phone.ID, ReportedBy: ada.ID, ReportedByDevice: phone.ID}
	if err := h.Store.Groups().InsertSkip(t.Context(), skip); err != nil {
		t.Fatal(err)
	}
	got, err := handlers.GetEncryptionGroup(ada.Ctx, api.GetEncryptionGroupRequestObject{ChannelId: channel})
	apitest.Answer(t, got)
	g := got.(api.GetEncryptionGroup200JSONResponse).Group
	if err != nil || g == nil || g.Generation != 0 || g.StartedBy != nil || len(g.Skipped) != 1 ||
		g.Skipped[0].UserId != types.UUID(ada.ID) || g.Skipped[0].DeviceId != types.UUID(phone.ID) {
		t.Errorf("group: %+v, %v", g, err)
	}
	body := api.ResetEncryptionGroupJSONRequestBody{DeviceId: types.UUID(phone.ID), GroupInfo: encryptiontest.GroupInfoOf(mlsgroups.GroupID(c.ID, 1), 0)}
	reset, err := handlers.ResetEncryptionGroup(ada.Ctx, api.ResetEncryptionGroupRequestObject{ChannelId: channel, Body: &body})
	apitest.Answer(t, reset)
	if err != nil || reset.(api.ResetEncryptionGroup201JSONResponse).Epoch != 0 {
		t.Fatalf("reset: %+v, %v", reset, err)
	}
	got, err = handlers.GetEncryptionGroup(ada.Ctx, api.GetEncryptionGroupRequestObject{ChannelId: channel})
	apitest.Answer(t, got)
	g = got.(api.GetEncryptionGroup200JSONResponse).Group
	if err != nil || g.Generation != 1 || g.StartedBy == nil || *g.StartedBy != types.UUID(ada.ID) || len(g.Skipped) != 0 {
		t.Errorf("after the reset: %+v, %v", g, err)
	}
}
