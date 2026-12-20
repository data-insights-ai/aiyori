// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A tool proposes; its owner finds it among their proposals and sends it
// with an edit, and the message is posted as the tool; anyone else finds
// none.
func TestAProposedMessageIsDecidedThroughTheProposals(t *testing.T) {
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	ada, bob, tool := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	c := newClient(t, now, ada, bob, tool)
	c.accounts.ServiceAccounts[tool] = ada
	c.as = ada
	channel, _ := c.said("hi")
	as := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	if _, err := c.parts.AddMember(as, uuid.UUID(channel.Id), tool); err != nil {
		t.Fatal(err)
	}

	if rec := c.do(http.MethodPost, "/message-proposals", map[string]any{"channelId": channel.Id, "markdown": "x"}); rec.Code != http.StatusForbidden {
		t.Errorf("a person proposes: %d %s", rec.Code, rec.Body)
	}
	c.as = tool
	created := c.do(http.MethodPost, "/message-proposals", map[string]any{"channelId": channel.Id, "markdown": "draft"})
	if created.Code != http.StatusCreated {
		t.Fatalf("propose: %d %s", created.Code, created.Body)
	}
	proposal := decode[api.MessageProposal](t, created)
	if proposal.AccountId != types.UUID(tool) || proposal.OwnerId != types.UUID(ada) {
		t.Errorf("proposal: %+v", proposal)
	}

	c.as = bob
	path := "/proposals/" + proposal.Id.String()
	if rec := c.do(http.MethodPost, path+"/acceptance", nil); rec.Code != http.StatusNotFound {
		t.Errorf("bob accepts: %d", rec.Code)
	}
	if list := decode[api.ProposalList](t, c.do(http.MethodGet, "/proposals", nil)); len(list.Items) != 0 {
		t.Errorf("bob's list: %+v", list.Items)
	}

	c.as = ada
	list := decode[api.ProposalList](t, c.do(http.MethodGet, "/proposals?kind=message", nil))
	if len(list.Items) != 1 || list.Items[0].Kind != "message" || list.Items[0].ProposedBy != types.UUID(tool) ||
		list.Items[0].Details["markdown"] != "draft" || !list.Items[0].Decidable {
		t.Errorf("list: %+v", list.Items)
	}
	if rec := c.do(http.MethodPost, path+"/acceptance", map[string]any{"edits": map[string]any{"markdown": ""}}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("an empty edit: %d %s", rec.Code, rec.Body)
	}
	sent := c.do(http.MethodPost, path+"/acceptance", map[string]any{"edits": map[string]any{"markdown": "final"}})
	if sent.Code != http.StatusOK {
		t.Fatalf("accept: %d %s", sent.Code, sent.Body)
	}
	if out := decode[api.ProposalOutcome](t, sent); out.Kind != "message" || out.Details["authorId"] != tool.String() || out.Details["markdown"] != "final" {
		t.Errorf("sent: %+v", out)
	}
	if rec := c.do(http.MethodPost, path+"/rejection", nil); rec.Code != http.StatusNotFound {
		t.Errorf("reject after the send: %d", rec.Code)
	}
}

// The owner's no discards the proposal; nothing is posted.
func TestARejectedMessageIsDiscarded(t *testing.T) {
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	ada, tool := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, now, ada, tool)
	c.accounts.ServiceAccounts[tool] = ada
	c.as = ada
	channel, _ := c.said("hi")
	as := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	if _, err := c.parts.AddMember(as, uuid.UUID(channel.Id), tool); err != nil {
		t.Fatal(err)
	}
	c.as = tool
	proposal := decode[api.MessageProposal](t, c.do(http.MethodPost, "/message-proposals", map[string]any{"channelId": channel.Id, "markdown": "draft"}))

	c.as = ada
	if rec := c.do(http.MethodPost, "/proposals/"+proposal.Id.String()+"/rejection", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("reject: %d %s", rec.Code, rec.Body)
	}
	if list := decode[api.ProposalList](t, c.do(http.MethodGet, "/proposals", nil)); len(list.Items) != 0 {
		t.Errorf("after the rejection: %+v", list.Items)
	}
}
