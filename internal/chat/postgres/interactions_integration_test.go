// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/outbox"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Buttons and forms against the real schema, as the app login: posting,
// answering once, the summaries, the sender's list, the export, the
// erasure and retention.
func TestInteractionsAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New(),
		chat.WithClock(func() time.Time { now = now.Add(time.Second); return now }))
	rooms := channels.New(service, store)
	posts := messages.New(service, store)
	kept := records.New(service, store)
	buttons := forms.New(service, store)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	asBob := identity.WithPrincipal(context.Background(), identity.Principal{UserID: bob, Role: identity.RoleMember})
	c := must(rooms.CreateChannel(asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)
	if _, err := rooms.Join(asBob, c.ID); err != nil {
		t.Fatal(err)
	}
	ui := must(rich.ParseUI([]byte(`{"components":[{"id":"root","component":"Column","children":["n","ok"]},
		{"id":"n","component":"TextField","label":"Note","name":"note"},{"id":"ok","component":"Button","label":"OK","action":"ok"}]}`)))(t)
	m := must(posts.Post(asAda, c.ID, chat.NewMessage{Markdown: "Sign off", Interaction: &chat.NewInteraction{UI: ui, PerPerson: true}}))(t)

	values := map[string]rich.FieldValue{"note": {Text: "done"}}
	if _, err := buttons.AnswerInteraction(asBob, m.ID, "ok", values); err != nil {
		t.Fatal(err)
	}
	if _, err := buttons.AnswerInteraction(asBob, m.ID, "ok", values); err == nil {
		t.Error("bob answered twice")
	}
	seen := must(service.Message(asBob, m.ID))(t)
	if seen.Interaction == nil || seen.Interaction.Answers.Count != 1 || seen.Interaction.Answers.Mine.Values["note"].Text != "done" ||
		seen.Interaction.Answers.Last.Values != nil || seen.Interaction.CanAnswer || seen.Interaction.UI.Components[1].Name != "note" {
		t.Errorf("bob sees %+v", seen.Interaction)
	}
	page := must(buttons.InteractionAnswers(asAda, m.ID, uuid.UUID{}, 10))(t)
	if len(page.Items) != 1 || page.Items[0].UserID != bob {
		t.Errorf("ada lists %+v", page.Items)
	}
	closed := must(buttons.UpdateInteraction(asAda, m.ID, chat.InteractionChange{Close: true}))(t)
	if !closed.Interaction.Closed() || !closed.Interaction.PerPerson {
		t.Errorf("closed %+v", closed.Interaction)
	}
	data := must(kept.PersonalDataOf(context.Background(), bob))(t)
	if len(data.Answers) != 1 || data.Answers[0].Values["note"].Text != "done" {
		t.Errorf("export %+v", data.Answers)
	}
	if err := kept.EraseMember(context.Background(), bob, nil); err != nil {
		t.Fatal(err)
	}
	if data := must(kept.PersonalDataOf(context.Background(), bob))(t); len(data.Answers) != 0 {
		t.Errorf("after erasure %+v", data.Answers)
	}
	// With the line that bob joined, which retention treats as any message
	// of its author (docs/explanation/system-messages.md).
	if n, err := kept.ExpireMessages(context.Background(), records.Expiry{Before: now.Add(time.Hour)}); err != nil || n != 2 {
		t.Fatalf("expire: %d, %v; want the form gone with its answers", n, err)
	}
}
