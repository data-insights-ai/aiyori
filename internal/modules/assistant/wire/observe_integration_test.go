// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package wire_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	answerjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/answering/jobs"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/observing"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/clients/llm"
	assistantpostgres "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// observed posts text as Ada in an observed channel and waits for the
// observer's job, which the work role runs as aiyori_work.
func (s *answerStack) observed(channelID uuid.UUID, text string) chat.MessageView {
	s.t.Helper()
	m, err := s.posts.Post(s.ada, channelID, chat.NewMessage{Markdown: text})
	if err != nil {
		s.t.Fatal(err)
	}
	s.awaitJob(answerjobs.ObserveKind, m.ID)
	return m
}

// Observing through the queue, with the work role's grants: the observer
// reacts, answers an open question, and pauses visibly, telling the
// admins, when billing refuses it; a change that could pay, made as serve,
// ends the pause.
func TestAnObserverWorksThroughTheQueueAsTheWorkRole(t *testing.T) {
	s := newStack(t)
	general := s.channel(chat.KindPublic, "general", s.helper)
	// Ada is the workspace's admin, whom a pause for billing tells.
	if _, err := s.pool.Pool().Exec(t.Context(), "UPDATE identity.users SET role = 'admin' WHERE id = $1", s.adaID()); err != nil {
		t.Fatal(err)
	}
	admin := identity.WithPrincipal(context.Background(), identity.Principal{UserID: s.adaID(), Role: identity.RoleAdmin})
	set := chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: s.helper}
	if _, err := s.rooms.UpdateChannel(admin, general, channels.ChannelChange{Assistant: &set}); err != nil {
		t.Fatal(err)
	}

	reacted := s.observed(general, "Shipped "+llm.FakeReact)
	if m, err := s.chats.Message(s.ada, reacted.ID); err != nil || len(m.Reactions) != 1 {
		t.Errorf("reactions %+v, %v", m.Reactions, err)
	}

	asked := s.observed(general, "When is the release?")
	s.awaitAnswer(asked.ID)
	replies, err := s.lists.Replies(s.ada, asked.ID, uuid.UUID{}, 0)
	if err != nil || len(replies.Items) != 1 || replies.Items[0].AuthorID != s.helper || replies.Items[0].Answer.State != chat.AnswerDone {
		t.Errorf("the observer's answer %+v, %v", replies.Items, err)
	}

	// serve's billing, which an admin changes; it ends pauses through chat.
	provider, err := llm.New(llm.Fake)
	if err != nil {
		t.Fatal(err)
	}
	bills := billing.NewService(billing.Ports{
		Store: assistantpostgres.NewBilling(s.pool), Spend: assistanttest.NewSpend(), Sealer: assistanttest.Sealer{}, Channels: s.chats,
		Pauses: observing.New(s.chats, testdb.ChatStore(s.pool)), Models: provider, Fallback: &billing.Fallback{Provider: llm.Fake},
	})
	if _, err := bills.SetPersonLimit(admin, s.helper, 0); err != nil {
		t.Fatal(err)
	}
	s.observed(general, "Anyone there?")
	c, err := s.chats.Channel(s.ada, general)
	if err != nil || c.ObservePause.Reason != chat.PauseSpendingLimit || !c.ObservePause.Paused(time.Now()) {
		t.Fatalf("pause %+v, %v", c.ObservePause, err)
	}
	var told int
	err = s.pool.Pool().QueryRow(t.Context(), "SELECT count(*) FROM outbox.outbox_entries"+
		" WHERE topic = $1 AND payload->>'channelId' = $2 AND payload->'recipients'->0->>'source' = $3",
		outbox.Notify, general.String(), string(observing.SourceObserverPaused)).Scan(&told)
	if err != nil || told != 1 {
		t.Errorf("notify requests for the pause: %d, %v", told, err)
	}
	if err := bills.DeletePersonLimit(admin, s.helper); err != nil {
		t.Fatal(err)
	}
	if c, err := s.chats.Channel(s.ada, general); err != nil || c.ObservePause.Paused(time.Now()) {
		t.Errorf("pause %+v after the limit went, %v", c.ObservePause, err)
	}
}
