// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrationstest

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/runtime/v2/batchworker"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// StoreContract is what every integrations.Store holds: this package's
// fake in its unit test and the postgres store in its integration test,
// so the fake cannot drift from the real store. open returns an empty
// store.
func StoreContract(t *testing.T, open func(t *testing.T) integrations.Store) {
	t.Run("webhooks and commands", func(t *testing.T) { kept(t, open(t)) })
	t.Run("a change, a new secret and the deletion", func(t *testing.T) { changed(t, open(t)) })
	t.Run("a pause only of a working, unprivileged webhook of its creator; the resume", func(t *testing.T) { paused(t, open(t)) })
	t.Run("deliveries: once per message or answer, claimed under a lease", func(t *testing.T) { queued(t, open(t)) })
	t.Run("a delivery's outcome, the log and the cleanup", func(t *testing.T) { finished(t, open(t)) })
	t.Run("events only in a transaction, which keeps nothing when it fails", func(t *testing.T) { transactions(t, open(t)) })
	t.Run("a service account's webhook, one per account", func(t *testing.T) { accounts(t, open(t)) })
}

// now is a time the database keeps exactly: microseconds, UTC.
var now = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)

// webhook is a new webhook of kind in channel.
func webhook(kind integrations.Kind, channel, creator uuid.UUID) integrations.Integration {
	i := integrations.Integration{
		ID: uuid.NewV7(), Kind: kind, Name: "CI", ChannelID: channel, AccountID: uuid.NewV7(), SecretSalt: bytes.Repeat([]byte{1}, 16),
		CreatedBy: creator, CreatedAt: now,
	}
	if kind == integrations.KindIncoming {
		i.TokenHash = bytes.Repeat([]byte{1}, 32)
	} else {
		i.URL, i.TriggerWords = "https://ci.example.org/", []string{"deploy"}
	}
	return i
}

func command(name string) integrations.Integration {
	return integrations.Integration{
		ID: uuid.NewV7(), Kind: integrations.KindCommand, Name: name, AccountID: uuid.NewV7(), URL: "https://cmd.example.org/",
		Description: "Deploy", ArgumentHint: "<env>", Visibility: module.SlashPublic, SecretSalt: bytes.Repeat([]byte{2}, 16),
		Bearer:    []byte("first"),
		CreatedBy: uuid.NewV7(), CreatedAt: now,
	}
}

func insert(t *testing.T, s integrations.Store, is ...integrations.Integration) {
	t.Helper()
	for _, i := range is {
		if err := s.InsertIntegration(t.Context(), i); err != nil {
			t.Fatal(err)
		}
	}
}

func ids(is []integrations.Integration) []uuid.UUID {
	out := make([]uuid.UUID, len(is))
	for n, i := range is {
		out[n] = i.ID
	}
	return out
}

func kept(t *testing.T, s integrations.Store) {
	ctx := t.Context()
	ada, channel := uuid.NewV7(), uuid.NewV7()
	in, out := webhook(integrations.KindIncoming, channel, ada), webhook(integrations.KindOutgoing, channel, ada)
	other := webhook(integrations.KindOutgoing, uuid.NewV7(), uuid.NewV7())
	in.Overrides = true
	deploy, build := command("deploy"), command("build")
	insert(t, s, in, out, other, deploy, build)
	if err := s.InsertIntegration(ctx, command("deploy")); !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("a taken command name: %v", err)
	}
	got, err := s.IntegrationByID(ctx, out.ID)
	if err != nil || got.Kind != out.Kind || got.Name != "CI" || got.ChannelID != channel || got.AccountID != out.AccountID || got.URL != out.URL ||
		!slices.Equal(got.TriggerWords, out.TriggerWords) || !bytes.Equal(got.SecretSalt, out.SecretSalt) || got.CreatedBy != ada || !got.CreatedAt.Equal(now) {
		t.Errorf("the outgoing webhook: %+v, %v", got, err)
	}
	if got, _ := s.IntegrationByID(ctx, in.ID); !got.Overrides || !bytes.Equal(got.TokenHash, in.TokenHash) {
		t.Errorf("the incoming webhook: %+v", got)
	}
	if _, err := s.IntegrationByID(ctx, uuid.NewV7()); !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("none: %v", err)
	}
	if list, err := s.IntegrationsOfChannel(ctx, channel); err != nil || !slices.Equal(ids(list), []uuid.UUID{in.ID, out.ID}) {
		t.Errorf("the channel's, oldest first: %+v, %v", list, err)
	}
	if list, _ := s.OutgoingOfChannel(ctx, channel); !slices.Equal(ids(list), []uuid.UUID{out.ID}) {
		t.Errorf("the channel's outgoing: %+v", list)
	}
	if list, _ := s.WebhooksCreatedBy(ctx, ada); !slices.Equal(ids(list), []uuid.UUID{in.ID, out.ID}) {
		t.Errorf("ada's: %+v", list)
	}
	if list, _ := s.Commands(ctx); !slices.Equal(ids(list), []uuid.UUID{build.ID, deploy.ID}) {
		t.Errorf("the commands, by name: %+v", list)
	}
	if got, err := s.CommandByName(ctx, "deploy"); err != nil || got.ID != deploy.ID ||
		got.Visibility != module.SlashPublic || got.ArgumentHint != "<env>" || string(got.Bearer) != "first" {
		t.Errorf("deploy: %+v, %v", got, err)
	}
	if _, err := s.CommandByName(ctx, "nothing"); !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("no such command: %v", err)
	}
	if yes, err := s.IsIntegrationAccount(ctx, in.AccountID); err != nil || !yes {
		t.Errorf("the webhook's account: %v, %v", yes, err)
	}
	if yes, _ := s.IsIntegrationAccount(ctx, ada); yes {
		t.Error("a person is an integration's account")
	}
}

func changed(t *testing.T, s integrations.Store) {
	ctx := t.Context()
	cmd := command("deploy")
	insert(t, s, cmd)
	change := cmd
	change.Name, change.Kind, change.CreatedBy = "renamed", integrations.KindOutgoing, uuid.NewV7()
	change.URL, change.TriggerWords, change.Description, change.ArgumentHint = "https://other.example.org/", []string{"go"}, "Other", "<x>"
	change.Visibility, change.Privileged, change.Overrides = module.SlashPrivate, true, true
	change.Bearer = []byte("sealed")
	if err := s.UpdateIntegration(ctx, change); err != nil {
		t.Fatal(err)
	}
	got, err := s.IntegrationByID(ctx, cmd.ID)
	if err != nil || got.Name != "deploy" || got.Kind != integrations.KindCommand || got.CreatedBy != cmd.CreatedBy || got.URL != change.URL ||
		!slices.Equal(got.TriggerWords, change.TriggerWords) || got.Description != "Other" || got.ArgumentHint != "<x>" ||
		got.Visibility != module.SlashPrivate || !got.Privileged || !got.Overrides || string(got.Bearer) != "sealed" {
		t.Errorf("after the change: %+v, %v", got, err)
	}
	salt := bytes.Repeat([]byte{3}, 16)
	if err := s.UpdateSecret(ctx, cmd.ID, nil, salt); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.IntegrationByID(ctx, cmd.ID); !bytes.Equal(got.SecretSalt, salt) || got.TokenHash != nil {
		t.Errorf("the new secret: %+v", got)
	}
	if err := s.UpdateIntegration(ctx, command("none")); !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("a change of none: %v", err)
	}
	if err := s.UpdateSecret(ctx, uuid.NewV7(), nil, salt); !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("a secret of none: %v", err)
	}
	if err := s.DeleteIntegration(ctx, cmd.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteIntegration(ctx, cmd.ID); !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
}

func paused(t *testing.T, s integrations.Store) {
	ctx := t.Context()
	hook := webhook(integrations.KindIncoming, uuid.NewV7(), uuid.NewV7())
	hook.Privileged = true
	insert(t, s, hook)
	insert(t, s, command("deploy"))
	working := func(want ...uuid.UUID) {
		t.Helper()
		if got, err := s.WorkingWebhooks(ctx); err != nil || !slices.Equal(ids(got), want) {
			t.Errorf("working: %v, %v, want %v", ids(got), err, want)
		}
	}
	working()
	resumer, told := uuid.NewV7(), []uuid.UUID{uuid.NewV7(), uuid.NewV7()}
	if paused, err := s.PauseWebhook(ctx, hook.ID, now, told, hook.CreatedBy); err != nil || paused {
		t.Errorf("a pause of a privileged one: %v, %v", paused, err)
	}
	hook.Privileged = false
	if err := s.UpdateIntegration(ctx, hook); err != nil {
		t.Fatal(err)
	}
	if paused, err := s.PauseWebhook(ctx, hook.ID, now, told, resumer); err != nil || paused {
		t.Errorf("a pause for another creator: %v, %v", paused, err)
	}
	working(hook.ID)
	paused, err := s.PauseWebhook(ctx, hook.ID, now, told, hook.CreatedBy)
	if err != nil || !paused {
		t.Fatalf("the pause: %v, %v", paused, err)
	}
	if got, _ := s.IntegrationByID(ctx, hook.ID); got.PausedAt == nil || !got.PausedAt.Equal(now) || !slices.Equal(got.PauseNotified, told) {
		t.Errorf("paused: %+v, told %v", got.PausedAt, got.PauseNotified)
	}
	if paused, err := s.PauseWebhook(ctx, hook.ID, now.Add(time.Second), nil, hook.CreatedBy); err != nil || paused {
		t.Errorf("a second pause: %v, %v", paused, err)
	}
	working()
	if err := s.ResumeWebhook(ctx, hook.ID, resumer); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.IntegrationByID(ctx, hook.ID); got.PausedAt != nil || len(got.PauseNotified) != 0 || got.CreatedBy != resumer {
		t.Errorf("resumed: %+v, told %v, by %s", got.PausedAt, got.PauseNotified, got.CreatedBy)
	}
	// A late pause decided on the creator before the resume finds another.
	if paused, err := s.PauseWebhook(ctx, hook.ID, now, told, hook.CreatedBy); err != nil || paused {
		t.Errorf("a late pause: %v, %v", paused, err)
	}
	if err := s.ResumeWebhook(ctx, uuid.NewV7(), resumer); !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("a resume of none: %v", err)
	}
}

// delivery is a new pending delivery of message for hook, due at.
func delivery(hook integrations.Integration, message uuid.UUID, at time.Time) integrations.Delivery {
	return integrations.Delivery{
		ID: uuid.NewV7(), IntegrationID: hook.ID, ChannelID: hook.ChannelID, MessageID: message,
		Status: egress.DeliveryPending, NextAttemptAt: &at, CreatedAt: at, UpdatedAt: at.Add(time.Hour),
	}
}

func deliver(t *testing.T, s integrations.Store, d integrations.Delivery) bool {
	t.Helper()
	fresh, err := s.InsertDelivery(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	return fresh
}

func queued(t *testing.T, s integrations.Store) {
	ctx := t.Context()
	hook := webhook(integrations.KindOutgoing, uuid.NewV7(), uuid.NewV7())
	insert(t, s, hook)
	message, answered, ada := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	second := delivery(hook, message, now.Add(time.Second))
	second.InvocationID = uuid.NewV7()
	if !deliver(t, s, second) || deliver(t, s, delivery(hook, message, now)) {
		t.Error("a message was queued twice for the webhook")
	}
	answer := delivery(hook, answered, now)
	answer.AnsweredBy, answer.Attempts, answer.CreatedAt = ada, 5, now.Add(-time.Hour)
	if !deliver(t, s, answer) || deliver(t, s, answer) {
		t.Error("an answer was queued twice")
	}
	other := delivery(hook, answered, now)
	other.AnsweredBy = uuid.NewV7()
	if !deliver(t, s, other) {
		t.Error("another person's answer to the same message was not queued")
	}
	if _, err := s.InsertDelivery(ctx, delivery(webhook(integrations.KindOutgoing, uuid.NewV7(), uuid.NewV7()), uuid.NewV7(), now)); err == nil {
		t.Error("a delivery of no integration was queued")
	}
	if busy, _ := s.ClaimDue(ctx, now, now.Add(time.Minute), 10, []uuid.UUID{hook.ID}); len(busy) != 0 {
		t.Errorf("claimed of a busy integration: %+v", busy)
	}
	if n, err := s.PendingDeliveries(ctx, hook.ID); err != nil || n != 3 {
		t.Errorf("pending: %d, %v", n, err)
	}
	due, err := s.ClaimDue(ctx, now, now.Add(time.Minute), 10, nil)
	if err != nil || len(due) != 2 {
		t.Fatalf("the two due at now: %+v, %v", due, err)
	}
	for _, d := range due {
		if d.Attempts != 1 || !d.NextAttemptAt.Equal(now.Add(time.Minute)) || d.AnsweredBy == (uuid.UUID{}) || d.MessageID != answered ||
			!d.CreatedAt.Equal(now) || !d.UpdatedAt.Equal(now) {
			t.Errorf("an answer's delivery, new and claimed: %+v", d)
		}
	}
	next, _ := s.ClaimDue(ctx, now.Add(time.Second), now.Add(time.Minute), 10, nil)
	if len(next) != 1 || next[0].ID != second.ID || !next[0].UpdatedAt.Equal(second.CreatedAt) || next[0].InvocationID != second.InvocationID {
		t.Errorf("the message's, changed when created: %+v", next)
	}
	if again, _ := s.ClaimDue(ctx, now.Add(30*time.Second), now.Add(2*time.Minute), 10, nil); len(again) != 0 {
		t.Errorf("claimed under a lease: %+v", again)
	}
	if limited, _ := s.ClaimDue(ctx, now.Add(time.Minute), now.Add(2*time.Minute), 2, nil); len(limited) != 2 {
		t.Errorf("two of three after the leases: %+v", limited)
	}
}

func finished(t *testing.T, s integrations.Store) {
	ctx := t.Context()
	hook := webhook(integrations.KindOutgoing, uuid.NewV7(), uuid.NewV7())
	insert(t, s, hook)
	first, second := delivery(hook, uuid.NewV7(), now), delivery(hook, uuid.NewV7(), now)
	deliver(t, s, first)
	deliver(t, s, second)
	due, _ := s.ClaimDue(ctx, now, now.Add(time.Minute), 1, nil)
	taken, _ := s.ClaimDue(ctx, now.Add(2*time.Minute), now.Add(3*time.Minute), 2, nil)
	if len(due) != 1 || len(taken) != 2 {
		t.Fatalf("claims %+v, %+v", due, taken)
	}
	done := due[0]
	done.Status, done.StatusCode, done.Error, done.NextAttemptAt, done.UpdatedAt = egress.DeliveryFailed, 502, "bad gateway", nil, now.Add(time.Minute)
	done.Attempts = 5                   // the outcome's count, which may give back a claim's (egress.Outcome)
	done.CreatedAt = now.Add(time.Hour) // what an outcome does not change
	if err := s.FinishDelivery(ctx, done, now.Add(time.Minute)); !errors.Is(err, batchworker.ErrLeaseLost) {
		t.Errorf("an outcome after the lease: %v", err)
	}
	if err := s.FinishDelivery(ctx, done, now.Add(3*time.Minute)); err != nil {
		t.Errorf("under the lease: %v", err)
	}
	if err := s.FinishDelivery(ctx, integrations.Delivery{ID: uuid.NewV7(), Status: egress.DeliveryDelivered}, now); err != nil {
		t.Errorf("a delivery that is gone: %v", err)
	}
	log, err := s.Deliveries(ctx, hook.ID, uuid.Max(), 10)
	if err != nil || len(log) != 2 || log[0].ID != second.ID || log[1].ID != first.ID {
		t.Fatalf("the log, newest first: %+v, %v", log, err)
	}
	if k := slices.IndexFunc(log, func(d integrations.Delivery) bool { return d.ID == done.ID }); k < 0 || outcome(log[k]) {
		t.Errorf("the outcome with its attempts, but not the creation: %+v", log)
	}
	if older, _ := s.Deliveries(ctx, hook.ID, second.ID, 10); len(older) != 1 || older[0].ID != first.ID {
		t.Errorf("behind the cursor: %+v", older)
	}
	if n, err := s.DeleteDeliveriesBefore(ctx, now.Add(time.Second)); err != nil || n != 1 {
		t.Errorf("the finished one deleted: %d, %v", n, err)
	}
	if err := s.DeleteIntegration(ctx, hook.ID); err != nil {
		t.Fatal(err)
	}
	if log, _ := s.Deliveries(ctx, hook.ID, uuid.Max(), 10); len(log) != 0 {
		t.Errorf("the deliveries outlived their webhook: %+v", log)
	}
}

// outcome reports whether d is not the failed outcome finished stored.
func outcome(d integrations.Delivery) bool {
	return d.Status != egress.DeliveryFailed || d.Attempts != 5 || !d.CreatedAt.Equal(now) || d.StatusCode != 502 || d.Error != "bad gateway"
}

func transactions(t *testing.T, s integrations.Store) {
	ctx := t.Context()
	hook := webhook(integrations.KindIncoming, uuid.NewV7(), uuid.NewV7())
	event := integrations.WebhooksEvent(hook.ChannelID)
	if err := s.Emit(ctx, event); err == nil {
		t.Error("an event outside a transaction was taken; it would go out with no change")
	}
	boom := errors.New("boom")
	err := s.InTx(ctx, func(ctx context.Context, tx integrations.Store) error {
		if err := tx.InsertIntegration(ctx, hook); err != nil {
			return err
		}
		if err := tx.Emit(ctx, event); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("the transaction: %v", err)
	}
	if _, err := s.IntegrationByID(ctx, hook.ID); !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("the failed transaction's webhook: %v", err)
	}
}

// accounts holds a service account's webhook: one per account, no
// channel, listed apart from the channels' webhooks, and its account no
// integration's.
func accounts(t *testing.T, s integrations.Store) {
	ctx := t.Context()
	ada, grok := uuid.NewV7(), uuid.NewV7()
	hook := integrations.Integration{
		ID: uuid.NewV7(), Kind: integrations.KindAccount, Name: "Grok", AccountID: grok, URL: "https://tool.example.org/",
		SecretSalt: bytes.Repeat([]byte{3}, 16), CreatedBy: ada, CreatedAt: now,
	}
	channel := webhook(integrations.KindOutgoing, uuid.NewV7(), ada)
	insert(t, s, hook, channel)
	again := hook
	again.ID = uuid.NewV7()
	err := s.InsertIntegration(ctx, again)
	if !errors.Is(err, integrations.ErrConflict) {
		t.Errorf("a second webhook of the account: %v", err)
	}
	got, err := s.AccountWebhookOf(ctx, grok)
	if err != nil || got.ID != hook.ID || got.ChannelID != (uuid.UUID{}) || got.URL != hook.URL {
		t.Errorf("the account's: %+v, %v", got, err)
	}
	_, err = s.AccountWebhookOf(ctx, uuid.NewV7())
	if !errors.Is(err, integrations.ErrNotFound) {
		t.Errorf("an account without: %v", err)
	}
	list, err := s.AccountWebhooks(ctx)
	if err != nil || !slices.Equal(ids(list), []uuid.UUID{hook.ID}) {
		t.Errorf("the accounts' webhooks: %+v, %v", list, err)
	}
	yes, err := s.IsIntegrationAccount(ctx, grok)
	if err != nil || yes {
		t.Errorf("the account is an integration's: %v, %v", yes, err)
	}
	working, err := s.WorkingWebhooks(ctx)
	if err != nil || !slices.Equal(ids(working), []uuid.UUID{channel.ID}) {
		t.Errorf("working webhooks: %+v, %v", working, err)
	}
}
