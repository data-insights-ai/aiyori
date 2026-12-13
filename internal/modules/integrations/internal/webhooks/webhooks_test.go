// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
)

func TestAnOwnerCreatesAnIncomingWebhookWhoseTokenIsShownOnce(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	c := h.Channel(alice, "deploys", chat.KindPublic)
	w := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: " Deploy bot "})
	if !strings.HasPrefix(w.Secret, integrations.TokenPrefix) || w.Name != "Deploy bot" {
		t.Fatalf("issued %+v", w)
	}
	if w.URL != "https://chat.example.org/api/v1/hooks/"+w.ID.String()+"?token="+w.Secret {
		t.Errorf("url %s", w.URL)
	}
	stored, _ := h.Store.IntegrationByID(t.Context(), w.ID)
	if strings.Contains(string(stored.TokenHash), w.Secret) || len(stored.TokenHash) != 32 {
		t.Error("the token is stored, not its hash")
	}
	members, _ := h.Chats.Members(alice, c.ID)
	if !slices.ContainsFunc(members, func(m chat.Member) bool { return m.UserID == w.AccountID }) {
		t.Error("the webhook's account did not join the channel")
	}
	if ev := h.Store.Events(); len(ev) != 1 || ev[0].Type != integrations.WebhooksChanged || ev[0].Topic != chat.ChannelTopic(c.ID) {
		t.Errorf("events %+v", ev)
	}
}

func TestOnlyOwnersAndAdminsWhoReadTheChannelManageWebhooks(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	bob, bobID := h.Member()
	admin, _ := h.Admin()
	public := h.Channel(alice, "general", chat.KindPublic)
	private := h.Channel(alice, "secret", chat.KindPrivate)
	if _, err := h.Parts.AddMember(alice, public.ID, bobID); err != nil {
		t.Fatal(err)
	}
	incoming := integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "x"}
	if _, err := h.Webhooks.CreateWebhook(bob, public.ID, incoming); !errors.Is(err, integrations.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
	if _, err := h.Webhooks.CreateWebhook(admin, public.ID, incoming); err != nil {
		t.Errorf("an admin in a public channel: %v", err)
	}
	if _, err := h.Webhooks.CreateWebhook(admin, private.ID, incoming); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an admin outside a private channel: %v, want ErrNotFound", err)
	}
	if _, err := h.Webhooks.Webhooks(bob, public.ID); !errors.Is(err, integrations.ErrForbidden) {
		t.Errorf("a member lists: %v", err)
	}
}

// Someone who does not manage the webhook's channel cannot change, rotate
// or delete it by its id: a member who is no owner is forbidden, and
// whoever does not read a private channel (an admin too) learns nothing of
// it. The webhook stays as it was, its token still valid.
func TestOutsidersCannotUpdateRotateOrDeleteAWebhook(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	bob, bobID := h.Member()
	carol, _ := h.Member()
	admin, _ := h.Admin()
	public := h.Channel(alice, "general", chat.KindPublic)
	private := h.Channel(alice, "secret", chat.KindPrivate)
	if _, err := h.Parts.AddMember(alice, public.ID, bobID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Parts.AddMember(alice, private.ID, bobID); err != nil {
		t.Fatal(err)
	}
	url := "https://ci.example.org/answers"
	for _, c := range []struct {
		name    string
		channel uuid.UUID
		caller  context.Context
		want    error
	}{
		{"a member of the public channel", public.ID, bob, integrations.ErrForbidden},
		{"a member of the private channel", private.ID, bob, integrations.ErrForbidden},
		{"someone outside the private channel", private.ID, carol, integrations.ErrNotFound},
		{"an admin outside the private channel", private.ID, admin, integrations.ErrNotFound},
	} {
		w := h.Webhook(alice, c.channel, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Bot"})
		_, err := h.Webhooks.UpdateWebhook(c.caller, w.ID, integrations.WebhookChange{URL: &url})
		if !errors.Is(err, c.want) {
			t.Errorf("%s updates: %v, want %v", c.name, err, c.want)
		}
		_, err = h.Webhooks.RotateWebhookSecret(c.caller, w.ID)
		if !errors.Is(err, c.want) {
			t.Errorf("%s rotates: %v, want %v", c.name, err, c.want)
		}
		err = h.Webhooks.DeleteWebhook(c.caller, w.ID)
		if !errors.Is(err, c.want) {
			t.Errorf("%s deletes: %v, want %v", c.name, err, c.want)
		}
		stored, err := h.Store.IntegrationByID(t.Context(), w.ID)
		if err != nil || stored.URL != "" {
			t.Errorf("%s: the webhook is now %+v, %v", c.name, stored, err)
		}
		err = h.Webhooks.VerifyToken(t.Context(), w.ID, w.Secret)
		if err != nil {
			t.Errorf("%s: the token no longer works: %v", c.name, err)
		}
	}
}

func TestWebhooksNeedAChannel(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	_, bobID := h.Member()
	direct, err := h.Parts.OpenDirect(alice, []uuid.UUID{bobID})
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.Webhooks.CreateWebhook(alice, direct.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "x"})
	if !errors.Is(err, integrations.ErrInvalidInput) {
		t.Errorf("in a direct conversation: %v", err)
	}
}

func TestAnOutgoingWebhookTakesAnHTTPURLAndOneWordTriggers(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	for _, in := range []integrations.NewWebhook{
		{Kind: integrations.KindOutgoing, Name: "x", URL: "ftp://example.org/"},
		{Kind: integrations.KindOutgoing, Name: "x", URL: "https://user:pw@example.org/"},
		{Kind: integrations.KindOutgoing, Name: "x", URL: "https://example.org/", TriggerWords: []string{"two words"}},
		{Kind: integrations.KindIncoming, Name: "x", URL: "ftp://example.org/"},
		{Kind: integrations.KindIncoming, Name: "x", TriggerWords: []string{"go"}},
		{Kind: "sideways", Name: "x"},
		{Kind: integrations.KindIncoming, Name: ""},
	} {
		if _, err := h.Webhooks.CreateWebhook(alice, c.ID, in); !errors.Is(err, integrations.ErrInvalidInput) {
			t.Errorf("%+v: %v, want ErrInvalidInput", in, err)
		}
	}
	w := h.Webhook(alice, c.ID, integrations.NewWebhook{
		Kind: integrations.KindOutgoing, Name: "CI", URL: "https://ci.example.org/hook", TriggerWords: []string{"Deploy", "deploy"},
	})
	if !strings.HasPrefix(w.Secret, "omsec_") || !slices.Equal(w.TriggerWords, []string{"deploy"}) {
		t.Errorf("issued %+v", w)
	}
}

func TestOwnersUpdateRotateAndDeleteWebhooks(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	out := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindOutgoing, Name: "CI", URL: "https://ci.example.org/a"})
	url, words := "https://ci.example.org/b", []string{"build"}
	updated, err := h.Webhooks.UpdateWebhook(alice, out.ID, integrations.WebhookChange{URL: &url, TriggerWords: &words})
	if err != nil || updated.URL != url || !slices.Equal(updated.TriggerWords, words) {
		t.Fatalf("update: %+v, %v", updated, err)
	}
	rotated, err := h.Webhooks.RotateWebhookSecret(alice, out.ID)
	if err != nil || rotated.Secret == out.Secret {
		t.Fatalf("rotate: %v", err)
	}
	in := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Bot"})
	if !strings.HasPrefix(in.SigningSecret, "omsec_") || in.Integration.URL != "" {
		t.Errorf("an incoming webhook issued %+v", in)
	}
	if got, err := h.Webhooks.UpdateWebhook(alice, in.ID, integrations.WebhookChange{URL: &url}); err != nil || got.URL != url {
		t.Errorf("an incoming webhook gets an action URL: %+v, %v", got, err)
	}
	if _, err := h.Webhooks.UpdateWebhook(alice, in.ID, integrations.WebhookChange{TriggerWords: &words}); !errors.Is(err, integrations.ErrInvalidInput) {
		t.Errorf("an incoming webhook gets trigger words: %v", err)
	}
	none := ""
	if got, err := h.Webhooks.UpdateWebhook(alice, in.ID, integrations.WebhookChange{URL: &none}); err != nil || got.URL != "" {
		t.Errorf("the action URL removed: %+v, %v", got, err)
	}
	if err := h.Webhooks.DeleteWebhook(alice, in.ID); err != nil {
		t.Fatal(err)
	}
	members, _ := h.Chats.Members(alice, c.ID)
	if slices.ContainsFunc(members, func(m chat.Member) bool { return m.UserID == in.AccountID }) {
		t.Error("the deleted webhook's account stayed in the channel")
	}
	list, _ := h.Webhooks.Webhooks(alice, c.ID)
	if len(list) != 1 || list[0].ID != out.ID {
		t.Errorf("webhooks %+v", list)
	}
}

// A channel owner does not take over the token of a webhook an admin
// created by rotating its secret.
func TestOnlyAnAdminRotatesAPrivilegedWebhooksSecret(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	admin, _ := h.Admin()
	c := h.Channel(alice, "ops", chat.KindPublic)
	w := h.Webhook(admin, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Bot"})
	if _, err := h.Webhooks.RotateWebhookSecret(alice, w.ID); !errors.Is(err, integrations.ErrForbidden) {
		t.Errorf("the owner rotates: %v", err)
	}
	if _, err := h.Webhooks.RotateWebhookSecret(admin, w.ID); err != nil {
		t.Errorf("the admin rotates: %v", err)
	}
}
