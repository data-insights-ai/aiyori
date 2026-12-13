// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"bytes"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/crypto/v2/envelope/kekstatic"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

var billedAt = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)

func TestThePolicyAndPersonLimitsAgainstPostgreSQL(t *testing.T) {
	store := postgres.NewBilling(must(testdb.New(t)))
	ctx := t.Context()
	if p, err := store.Policy(ctx); err != nil || p != billing.PolicyOrganization {
		t.Fatalf("default policy %s, %v", p, err)
	}
	if err := store.SetPolicy(ctx, billing.PolicyMixed, uuid.NewV7(), billedAt, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	if p, _ := store.Policy(ctx); p != billing.PolicyMixed {
		t.Errorf("policy %s", p)
	}
	person := uuid.NewV7()
	err := store.SetPersonLimit(ctx, billing.PersonLimit{UserID: person, MonthlyLimit: 250, UpdatedBy: uuid.NewV7(), UpdatedAt: billedAt}, assistant.Event{})
	if err != nil {
		t.Fatal(err)
	}
	if l, _ := store.PersonLimit(ctx, person); l == nil || *l != 250 {
		t.Errorf("person limit %v", l)
	}
	if l, _ := store.PersonLimit(ctx, uuid.NewV7()); l != nil {
		t.Errorf("a person without a limit has %v", *l)
	}
	if err := store.DeletePersonLimit(ctx, person, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
}

// Keys are stored sealed, one per owner and provider.
func TestKeysAgainstPostgreSQL(t *testing.T) {
	store := postgres.NewBilling(must(testdb.New(t)))
	ctx := t.Context()
	kek, err := kekstatic.NewKEK("test", bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	box := envelope.NewBox(kek, "test")
	org := billing.Key{ID: uuid.NewV7(), Scope: runs.ScopeOrganization, Provider: "anthropic", Last4: "1234",
		MonthlyLimit: new(billing.Micros(5_000_000)), PersonLimit: new(billing.Micros(1_000_000)), CreatedBy: uuid.NewV7(), CreatedAt: billedAt, UpdatedAt: billedAt}
	sealed, err := box.Seal(ctx, []byte("sk-ant-secret-1234"), org.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.InsertKey(ctx, org, sealed, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	again := org
	again.ID = uuid.NewV7()
	if err := store.InsertKey(ctx, again, sealed, assistant.Event{}); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("a second anthropic key of the organization: %v", err)
	}
	channel := billing.Key{
		ID: uuid.NewV7(), Scope: runs.ScopeChannel, OwnerID: uuid.NewV7(), Provider: "anthropic", Last4: "abcd",
		CreatedBy: uuid.NewV7(), CreatedAt: billedAt, UpdatedAt: billedAt,
	}
	if err := store.InsertKey(ctx, channel, sealed, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Key(ctx, org.ID); err != nil || *got.MonthlyLimit != 5_000_000 || *got.PersonLimit != 1_000_000 || got.OwnerID != uuid.Nil() {
		t.Errorf("key %+v, %v", got, err)
	}
	stored, _ := store.Sealed(ctx, org.ID)
	if plain, err := box.Open(ctx, stored, org.ID.String()); err != nil || string(plain) != "sk-ant-secret-1234" || bytes.Contains(stored, plain) {
		t.Errorf("open %q, %v", plain, err)
	}
	if listed, _ := store.Keys(ctx, runs.ScopeChannel, []uuid.UUID{channel.OwnerID}); len(listed) != 1 || listed[0].ID != channel.ID {
		t.Errorf("channel keys %+v", listed)
	}
	if err := store.SetLimits(ctx, org.ID, nil, nil, billedAt, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.Key(ctx, org.ID); got.MonthlyLimit != nil || got.PersonLimit != nil {
		t.Errorf("limits not removed: %+v", got)
	}
	if err := store.ReplaceSecret(ctx, uuid.NewV7(), sealed, "wxyz", billedAt, assistant.Event{}); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("replace an unknown key: %v", err)
	}
	if err := store.DeleteKey(ctx, org.ID, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Key(ctx, org.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("deleted key: %v", err)
	}
}

// What a key paid and the usage are summed from the runs, per span and
// person.
func TestSpendAndUsageAgainstPostgreSQL(t *testing.T) {
	pool := must(testdb.New(t))
	store, recorder := postgres.NewBilling(pool), postgres.NewStore(pool)
	ctx := t.Context()
	key, channel, person := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for i, cost := range []float64{0.25, 0.5} {
		run := runs.Run{
			ID: uuid.NewV7(), AssistantID: uuid.NewV7(), ChannelID: channel, MessageID: uuid.NewV7(), RequestedBy: person,
			Trigger: runs.TriggerMention, Payer: runs.PayerChannel, State: chat.AnswerWriting, StartedAt: billedAt.Add(time.Duration(i) * time.Minute),
		}
		if _, err := recorder.StartRun(ctx, run, 30); err != nil {
			t.Fatal(err)
		}
		run.State, run.KeyID, run.KeyScope, run.Provider = chat.AnswerDone, key, runs.ScopeOrganization, "anthropic"
		run.Usage = runs.Usage{Model: "claude-haiku-5", InputTokens: 100, OutputTokens: 10, CostUSD: cost}
		if err := recorder.FinishRun(ctx, run); err != nil {
			t.Fatal(err)
		}
		if got, _ := recorder.Run(ctx, run.ID); got.KeyID != key || got.KeyScope != runs.ScopeOrganization || got.Provider != "anthropic" {
			t.Errorf("run %+v", got)
		}
	}
	from, to := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		person   *uuid.UUID
		from, to time.Time
		want     billing.Micros
	}{
		"the month": {nil, from, to, 750_000}, "the person": {&person, from, to, 750_000},
		"someone else": {new(uuid.NewV7()), from, to, 0}, "the next month": {nil, to, to.AddDate(0, 1, 0), 0},
	} {
		if spent, err := store.Spent(ctx, key, tc.person, tc.from, tc.to); err != nil || spent != tc.want {
			t.Errorf("%s: spent %d, %v", name, spent, err)
		}
	}
	for by, group := range map[billing.Grouping]string{billing.ByPerson: person.String(), billing.ByChannel: channel.String(), billing.ByModel: "claude-haiku-5"} {
		rows, err := store.Usage(ctx, billing.UsageQuery{From: from, To: to, By: by, PersonID: &person})
		want := billing.UsageRow{Group: group, Runs: 2, InputTokens: 200, OutputTokens: 20, Cost: 750_000}
		if by == billing.ByModel {
			want.Provider = "anthropic"
		}
		if err != nil || len(rows) != 1 || rows[0] != want {
			t.Errorf("usage by %s: %+v, %v", by, rows, err)
		}
	}
}

// The configured fallback key's spend is that of the runs it paid: without
// a key id, but as the organization's.
func TestTheConfiguredKeysSpendAgainstPostgreSQL(t *testing.T) {
	pool := must(testdb.New(t))
	store, recorder := postgres.NewBilling(pool), postgres.NewStore(pool)
	ctx := t.Context()
	person := uuid.NewV7()
	for _, paid := range []struct {
		key   uuid.UUID
		scope runs.KeyScope
		cost  float64
	}{{uuid.Nil(), runs.ScopeOrganization, 0.25}, {uuid.Nil(), "", 0.5}, {uuid.NewV7(), runs.ScopeOrganization, 1}} {
		run := runs.Run{
			ID: uuid.NewV7(), AssistantID: uuid.NewV7(), ChannelID: uuid.NewV7(), MessageID: uuid.NewV7(), RequestedBy: person,
			Trigger: runs.TriggerMention, Payer: runs.PayerChannel, State: chat.AnswerWriting, StartedAt: billedAt,
		}
		if _, err := recorder.StartRun(ctx, run, 30); err != nil {
			t.Fatal(err)
		}
		run.State, run.KeyID, run.KeyScope = chat.AnswerDone, paid.key, paid.scope
		run.Usage = runs.Usage{Model: "claude-haiku-5", CostUSD: paid.cost}
		if err := recorder.FinishRun(ctx, run); err != nil {
			t.Fatal(err)
		}
	}
	from, to := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if spent, err := store.Spent(ctx, uuid.Nil(), &person, from, to); err != nil || spent != 250_000 {
		t.Errorf("the configured key's spend %d, %v", spent, err)
	}
}
