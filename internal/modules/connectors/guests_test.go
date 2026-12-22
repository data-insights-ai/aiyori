// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/connectorstest"
)

// A run in a conversation with a guest (docs/explanation/guests.md) is offered no
// connector bound to the organization, and a connector bound to its
// channel signs in with the channel's own connection, never the
// organization's that an admin let channels use.
func TestARunWithAGuestReachesOnlyItsChannelsConnections(t *testing.T) {
	w := newWorld(t)
	w.bind(w.admin, connectors.ScopeOrganization, uuid.UUID{})
	w.connect(w.admin, connectors.SideOrganization, uuid.UUID{}, connectors.Tokens{Access: "org"})
	w.connect(w.ada, connectors.SideChannel, w.channel, connectors.Tokens{Access: "channel"})
	run := connectors.Run{AssistantID: uuid.NewV7(), ChannelID: w.channel, Guests: true}
	if tools, err := toolsOf(w.runtime.Tools(t.Context(), run)); err != nil || len(tools) != 0 {
		t.Errorf("an organization connector was offered with a guest: %v %v", names(tools), err)
	}

	other := uuid.NewV7()
	w.bind(w.admin, connectors.ScopeChannel, other)
	if _, err := w.service.UpdateServer(w.admin, w.server.ID, connectors.ServerChange{ChannelsUseOrganization: new(true)}); err != nil {
		t.Fatal(err)
	}
	inOther := connectors.Run{AssistantID: run.AssistantID, ChannelID: other, Guests: true}
	tool := connectors.Tool{ServerID: w.server.ID, Remote: "search"}
	_, err := w.runtime.Call(t.Context(), inOther, tool, nil, false)
	if err == nil || slices.ContainsFunc(w.remote.Called(), func(c connectorstest.RemoteCall) bool { return c.Token == "org" }) {
		t.Errorf("a guest's channel signed in with the organization's connection: %v", err)
	}
	inOther.Guests = false
	if res, err := w.runtime.Call(t.Context(), inOther, tool, nil, false); err != nil || res.Side != "organization" {
		t.Errorf("without a guest the allowed fallback: %+v %v", res, err)
	}

	w.bind(w.ada, connectors.ScopeChannel, w.channel)
	tools, err := toolsOf(w.runtime.Tools(t.Context(), run))
	if err != nil || len(tools) == 0 {
		t.Fatalf("the channel's own connector: %v %v", names(tools), err)
	}
	if res, err := w.runtime.Call(t.Context(), run, tools[0], nil, false); err != nil || res.Side != "channel" {
		t.Errorf("the channel's own connection: %+v %v", res, err)
	}
}

// A long job's polling beside a guest keeps to the channel's own
// connection: once that is gone it is not connected, and never falls back
// to the organization's connection the channel's run may not use.
func TestALongJobBesideAGuestNeverFallsBackToTheOrganization(t *testing.T) {
	w := newWorld(t)
	w.bind(w.ada, connectors.ScopeChannel, w.channel)
	if _, err := w.service.UpdateServer(w.admin, w.server.ID, connectors.ServerChange{ChannelsUseOrganization: new(true)}); err != nil {
		t.Fatal(err)
	}
	w.connect(w.admin, connectors.SideOrganization, uuid.UUID{}, connectors.Tokens{Access: "org"})
	own := w.connect(w.ada, connectors.SideChannel, w.channel, connectors.Tokens{Access: "channel"})
	if err := w.service.Disconnect(w.ada, own.ID); err != nil {
		t.Fatal(err)
	}
	run := connectors.Run{AssistantID: uuid.NewV7(), ChannelID: w.channel, Guests: true}
	if _, err := w.runtime.TaskStatus(t.Context(), run, w.server.ID, "job"); err == nil {
		t.Error("a guest's long job was polled with the organization's connection")
	}
	if slices.ContainsFunc(w.remote.Called(), func(c connectorstest.RemoteCall) bool { return c.Token == "org" }) {
		t.Error("the organization's token reached the server")
	}
}
