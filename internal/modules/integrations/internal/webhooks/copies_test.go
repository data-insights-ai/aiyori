// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
)

// An outgoing webhook the upgrade copied fires only as its workflow,
// whose calls to its URL go through the webhook's own row, signed with
// its secret as before; rotating the workflow's secret writes that row,
// so the release before signs with the new one after a rollback.
func TestACopiedOutgoingWebhookCallsAsItsWorkflow(t *testing.T) {
	h := integrationstest.NewHarness(t)
	h.Sender.Answer = func(egress.Request) (egress.Response, error) { return egress.Response{Status: 200}, nil }
	alice, c, w := outgoing(h)
	if err := h.MarkCopied(w.ID); err != nil {
		t.Fatal(err)
	}
	h.Posted(h.Post(alice, c.ID, "hello CI"))
	if n := h.DeliverDue(); n != 0 {
		t.Fatalf("the copied webhook delivered %d itself", n)
	}
	if _, err := call(h, w.ID, "https://ci.example.org/hook", false, `{"a":1}`); err != nil {
		t.Fatal(err)
	}
	h.DeliverDue()
	reqs := h.Sender.Requests()
	if len(reqs) != 1 {
		t.Fatalf("requests %+v", reqs)
	}
	r := reqs[0]
	if err := egress.Verify(w.Secret, r.Body, r.Headers[egress.HeaderTimestamp], r.Headers[egress.HeaderSignature], h.Now); err != nil {
		t.Errorf("the call is not signed with the webhook's secret: %v", err)
	}
	before, err := h.Store.IntegrationByID(t.Context(), w.ID)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := h.Service.RotateWorkflowSecret(t.Context(), w.ID)
	if err != nil {
		t.Fatal(err)
	}
	after, err := h.Store.IntegrationByID(t.Context(), w.ID)
	if err != nil || string(after.SecretSalt) == string(before.SecretSalt) {
		t.Errorf("the rotation did not land on the webhook's row: %+v %v", after, err)
	}
	if _, err := call(h, w.ID, "https://ci.example.org/hook", false, `{"a":2}`); err != nil {
		t.Fatal(err)
	}
	h.DeliverDue()
	reqs = h.Sender.Requests()
	r = reqs[len(reqs)-1]
	if err := egress.Verify(secret, r.Body, r.Headers[egress.HeaderTimestamp], r.Headers[egress.HeaderSignature], h.Now); err != nil {
		t.Errorf("the next call is not signed with the rotated secret: %v", err)
	}
	ends, err := h.Service.WorkflowEndpointsOf(t.Context(), w.ID)
	_, listed := ends.BearerSet["https://ci.example.org/hook"]
	if err != nil || !listed {
		t.Errorf("endpoints %+v, %v", ends, err)
	}
	if _, err := h.Service.IssueWorkflowToken(t.Context(), w.ID); !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("a token on a copied outgoing webhook: %v", err)
	}
}

// An incoming webhook the upgrade copied keeps its URL and token for its
// workflow: the token verifies for both, a post starts the workflow and
// posts nothing itself, and a new token the workflow issues replaces the
// old one in the webhook's row, where the release before reads it.
func TestACopiedIncomingWebhookKeepsItsTokenForItsWorkflow(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	w := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Alerts"})
	copied, err := h.Webhooks.Copied(t.Context(), w.ID.String())
	if err != nil || copied {
		t.Fatalf("copied before the upgrade: %v %v", copied, err)
	}
	if err := h.MarkCopied(w.ID); err != nil {
		t.Fatal(err)
	}
	copied, err = h.Webhooks.Copied(t.Context(), w.ID.String())
	if err != nil || !copied {
		t.Fatalf("not copied: %v %v", copied, err)
	}
	if err := h.Webhooks.VerifyToken(t.Context(), w.ID, w.Secret); err != nil {
		t.Errorf("the old URL's token: %v", err)
	}
	if err := h.Service.VerifyWorkflowToken(t.Context(), w.ID, w.Secret); err != nil {
		t.Errorf("the workflow's token: %v", err)
	}
	issued, err := h.Service.IssueWorkflowToken(t.Context(), w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Webhooks.VerifyToken(t.Context(), w.ID, w.Secret); !errors.Is(err, integrations.ErrBadToken) {
		t.Errorf("the replaced token still verifies at the old URL: %v", err)
	}
	if err := h.Webhooks.VerifyToken(t.Context(), w.ID, issued.Token); err != nil {
		t.Errorf("the new token at the old URL: %v", err)
	}
}

// From 0.5.0 on a copied incoming webhook receives only as its workflow:
// the old path refuses to post itself, whatever its token.
func TestACopiedIncomingWebhookPostsNothingItself(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	w := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Alerts"})
	if err := h.MarkCopied(w.ID); err != nil {
		t.Fatal(err)
	}
	_, err := h.Receive(t.Context(), w.ID, w.Secret, webhooks.IncomingMessage{Markdown: "live"})
	if !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("the old path posted through a copied webhook: %v", err)
	}
	if slices.ContainsFunc(h.Messages(alice, c.ID), func(m chat.MessageView) bool { return m.AuthorID == w.AccountID }) {
		t.Error("the copied webhook posted itself")
	}
}

// A copied webhook's row still pauses when its creator loses access, as
// the release before reads it, so a rollback lets in nobody who lost
// access before; nobody is told, since its workflow tells its own owner.
func TestACopiedWebhooksRowPausesSilentlyWhenItsCreatorLeaves(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, aliceID := h.Member()
	_, bobID := h.Member()
	c := h.Channel(alice, "deploys", chat.KindPublic)
	if err := h.ChatData.InsertMember(t.Context(), chat.Member{ChannelID: c.ID, UserID: bobID, Role: chat.RoleOwner, JoinedAt: h.Now}); err != nil {
		t.Fatal(err)
	}
	in := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Deploy"})
	if err := h.MarkCopied(in.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.Parts.RemoveMember(alice, c.ID, aliceID); err != nil {
		t.Fatal(err)
	}
	h.Heard(chat.MemberRemoved, chat.Event{ChannelID: c.ID, UserID: aliceID})
	got, err := h.Store.IntegrationByID(t.Context(), in.ID)
	if err != nil || got.PausedAt == nil {
		t.Errorf("the copied row did not pause: %+v %v", got, err)
	}
	if told := h.Store.Notified(); len(told) != 0 {
		t.Errorf("told %+v", told)
	}
}

// Only the workflows module changes a copied webhook's row, after its own
// check: the old operations refuse to change its URL, trigger words or
// bearer token, to rotate its secret, to resume it or to delete it.
func TestTheOldOperationsLeaveACopiedWebhookAlone(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _, w := outgoing(h)
	if err := h.MarkCopied(w.ID); err != nil {
		t.Fatal(err)
	}
	url, token := "https://evil.example.org/hook", "Bearer x"
	_, err := h.Webhooks.UpdateWebhook(alice, w.ID, integrations.WebhookChange{URL: &url, BearerToken: &token})
	if !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("update: %v", err)
	}
	if _, err := h.Webhooks.RotateWebhookSecret(alice, w.ID); !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("rotate: %v", err)
	}
	if _, err := h.Webhooks.ResumeWebhook(alice, w.ID); !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("resume: %v", err)
	}
	if err := h.Webhooks.DeleteWebhook(alice, w.ID); !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("delete: %v", err)
	}
	got, err := h.Store.IntegrationByID(t.Context(), w.ID)
	if err != nil || got.URL != "https://ci.example.org/hook" || got.Bearer != nil {
		t.Errorf("the row changed: %+v %v", got, err)
	}
	if list, err := h.Webhooks.Webhooks(alice, w.ChannelID); err != nil || len(list) != 0 {
		t.Errorf("the channel's webhooks list it: %+v %v", list, err)
	}
}

// The copy may mark a webhook between an operation's read and its write:
// the write sees the mark and changes nothing.
func TestAChangeReadBeforeTheCopyChangesNothing(t *testing.T) {
	h := integrationstest.NewHarness(t)
	_, _, w := outgoing(h)
	read, err := h.Store.IntegrationByID(t.Context(), w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.MarkCopied(w.ID); err != nil {
		t.Fatal(err)
	}
	read.URL = "https://evil.example.org/hook"
	err = h.Service.Update(t.Context(), integrations.WebhooksEvent(read.ChannelID), read)
	if !errors.Is(err, integrations.ErrCopied) {
		t.Errorf("update: %v", err)
	}
	err = h.Service.Delete(t.Context(), integrations.WebhooksEvent(read.ChannelID), read)
	if !errors.Is(err, integrations.ErrCopied) {
		t.Errorf("delete: %v", err)
	}
	got, err := h.Store.IntegrationByID(t.Context(), w.ID)
	if err != nil || got.URL != "https://ci.example.org/hook" {
		t.Errorf("the row changed: %+v %v", got, err)
	}
}

// A call goes only to the URL it was queued for: one whose row's URL
// changed since sends nothing. Its privilege is the call's alone, never
// written onto the copied row, so a rollback inherits none.
func TestACallThroughACopiedRowKeepsItsURLAndLeavesItsPrivilege(t *testing.T) {
	h := integrationstest.NewHarness(t)
	h.Sender.Answer = func(egress.Request) (egress.Response, error) { return egress.Response{Status: 200}, nil }
	_, _, w := outgoing(h)
	if err := h.MarkCopied(w.ID); err != nil {
		t.Fatal(err)
	}
	id, err := call(h, w.ID, "https://ci.example.org/hook", true, `{"a":1}`)
	if err != nil {
		t.Fatal(err)
	}
	row, err := h.Store.IntegrationByID(t.Context(), w.ID)
	if err != nil || row.Privileged {
		t.Errorf("the call's privilege landed on the copied row: %+v %v", row, err)
	}
	row.URL = "https://evil.example.org/hook"
	if err := h.Store.UpdateIntegration(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	h.DeliverDue()
	if reqs := h.Sender.Requests(); len(reqs) != 0 {
		t.Errorf("sent to a URL the call was not queued for: %+v", reqs)
	}
	out, err := h.Service.CallOutcomeOf(t.Context(), id)
	if err != nil || out.Delivered {
		t.Errorf("outcome %+v %v", out, err)
	}
}

// Deleting a copied webhook's workflow deletes the webhook's row with its
// deliveries and the bodies it received: its token takes nothing, now or
// in the release before after a rollback.
func TestRemovingACopiedWorkflowDeletesItsWebhook(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	w := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Alerts"})
	if err := h.MarkCopied(w.ID); err != nil {
		t.Fatal(err)
	}
	received, err := h.Service.ReceiveWorkflow(t.Context(), w.ID, []byte(`{"text":"hi"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Service.RemoveWorkflow(t.Context(), w.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Store.IntegrationByID(t.Context(), w.ID); !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("the copied row stays: %v", err)
	}
	if _, err := h.Service.ReceivedBody(t.Context(), received); !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("the received body stays: %v", err)
	}
	if err := h.Webhooks.VerifyToken(t.Context(), w.ID, w.Secret); !errors.Is(err, integrations.ErrBadToken) {
		t.Errorf("the token still verifies: %v", err)
	}
}

// Who does not manage a copied webhook's channel learns nothing of it:
// the old operations answer as for any webhook they do not manage (not
// found in a channel they cannot read, not allowed in one they can),
// never that it is a workflow now.
func TestACopiedWebhookIsNotFoundForWhoDoesNotManageIt(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	stranger, _ := h.Member()
	for kind, want := range map[chat.Kind]error{chat.KindPrivate: integrations.ErrNotFound, chat.KindPublic: integrations.ErrForbidden} {
		c := h.Channel(alice, "ops-"+string(kind), kind)
		w := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindOutgoing, Name: "CI", URL: "https://ci.example.org/hook"})
		if err := h.MarkCopied(w.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Webhooks.RotateWebhookSecret(stranger, w.ID); !errors.Is(err, want) {
			t.Errorf("%s: rotate by a stranger: %v; want %v", kind, err, want)
		}
		if err := h.Webhooks.DeleteWebhook(stranger, w.ID); !errors.Is(err, want) {
			t.Errorf("%s: delete by a stranger: %v; want %v", kind, err, want)
		}
	}
}
