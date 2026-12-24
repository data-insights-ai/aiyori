// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Every kind of text a run reads has its word in the contract.
func TestAProposalNamesWhatItsPersonDidNotWrite(t *testing.T) {
	at, message := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC), uuid.NewV7()
	from := []foreign.Origin{
		{Kind: foreign.OriginMessage, ID: message.String()}, {Kind: foreign.OriginTrigger}, {Kind: foreign.OriginToolResult},
		{Kind: foreign.OriginFile}, {Kind: foreign.OriginInstruction},
	}
	got := toProposal(&workflows.Proposal{At: at, Foreign: []workflows.ForeignInput{{
		Value: "https://evil.example", From: from, Paths: []string{"/definition/steps/0/url"},
	}}})
	if got.ProposedBy != nil || !got.ExpiresAt.Equal(at.AddDate(0, 0, workflows.DraftDays)) || len(got.ForeignInput) != 1 {
		t.Fatalf("proposal %+v", got)
	}
	in := got.ForeignInput[0]
	if in.Value != "https://evil.example" || !slices.Equal(in.Paths, []string{"/definition/steps/0/url"}) || len(in.From) != len(from) {
		t.Errorf("foreign input %+v", in)
	}
	for _, o := range in.From {
		if !o.Kind.Valid() || (o.MessageId != nil) != (o.Kind == api.WorkflowInputOriginKindMessage) {
			t.Errorf("origin %+v", o)
		}
	}
	if toProposal(nil) != nil {
		t.Error("a workflow has a proposal")
	}
}

// A draft waits under its proposer and in its channel, until it expires.
func TestADraftWaitsUnderItsProposer(t *testing.T) {
	person, bot, channel, at := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	waiting := Proposals{}.reviewWaiting(identity.WithPrincipal(t.Context(), identity.Principal{UserID: person}))
	r := workflows.Review{WorkflowID: uuid.NewV7(), Name: "Digest", CreatedAt: at, Draft: true, ProposedBy: bot, ChannelID: channel}
	got := waiting(r)
	details := got.Details.(api.WorkflowReview)
	if got.ProposedBy != bot || got.ChannelID != channel || got.Decidable || details.Draft == nil || !*details.Draft || got.ExpiresAt.IsZero() {
		t.Errorf("a draft: %+v", got)
	}
	got = waiting(workflows.Review{WorkflowID: uuid.NewV7(), Name: "Report", CreatedAt: at})
	if got.ProposedBy != person || got.Details.(api.WorkflowReview).Draft != nil || !got.ExpiresAt.IsZero() {
		t.Errorf("a copy: %+v", got)
	}
}

func TestTheClientsToolCreatesADraft(t *testing.T) {
	tool := MCPTools()[0]
	args := tool.Arguments(map[string]any{"name": "Digest", "draft": false})
	if body := args["body"].(map[string]any); tool.Operation != "createWorkflow" || body["draft"] != true || body["name"] != "Digest" {
		t.Errorf("%s with %v", tool.Operation, args)
	}
}
