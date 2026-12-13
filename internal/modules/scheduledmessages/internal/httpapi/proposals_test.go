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

// A tool proposes, its owner lists and sends with an edit, and the
// message is posted as the tool; anyone else gets a 404.
func TestTheProposalOperations(t *testing.T) {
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
	path := "/message-proposals/" + proposal.Id.String()
	if rec := c.do(http.MethodPost, path+"/send", nil); rec.Code != http.StatusNotFound {
		t.Errorf("bob sends: %d", rec.Code)
	}

	c.as = ada
	list := decode[api.MessageProposalList](t, c.do(http.MethodGet, "/message-proposals", nil))
	if len(list.Items) != 1 || list.Items[0].Markdown != "draft" {
		t.Errorf("list: %+v", list.Items)
	}
	sent := c.do(http.MethodPost, path+"/send", map[string]any{"markdown": "final"})
	if sent.Code != http.StatusCreated {
		t.Fatalf("send: %d %s", sent.Code, sent.Body)
	}
	if m := decode[api.Message](t, sent); m.AuthorId != types.UUID(tool) || m.Markdown != "final" {
		t.Errorf("sent: %+v", m)
	}
	if rec := c.do(http.MethodDelete, path, nil); rec.Code != http.StatusNotFound {
		t.Errorf("discard after the send: %d", rec.Code)
	}
}
