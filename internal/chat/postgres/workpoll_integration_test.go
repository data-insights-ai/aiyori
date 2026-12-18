// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// An assistant's create_poll makes its open answer the poll from the work
// role, where assistants answer and which writes only their answers:
// plain and anonymous. People then vote on it in the api.
func TestAnAssistantsPollIsItsAnswerInTheWorkRole(t *testing.T) {
	w := newPollWorld(t)
	assistant := uuid.NewV7()
	accounts := assistants.AssistantAccounts{
		Accounts:   chattest.Accounts{w.ada: true, w.bob: true, w.cyd: true, assistant: true},
		Assistants: map[uuid.UUID]bool{assistant: true},
	}
	api := chat.NewService(w.store, accounts, membackend.New())
	if _, err := channels.New(api, w.store).AddMember(w.as(w.ada), w.channel, assistant); err != nil {
		t.Fatal(err)
	}
	work := postgres.NewStore(testdb.Pool(t, w.db, "aiyori_work"), outbox.NewWriter(outbox.Table(w.pool), nil))
	shower := polls.New(chat.NewService(work, accounts, membackend.New()), work)
	for _, ballot := range []chat.PollBallot{chat.BallotOpen, chat.BallotAnonymous} {
		t.Run(string(ballot), func(t *testing.T) {
			answer := must(messages.New(api, w.store).Post(w.as(assistant), w.channel, chat.NewMessage{Markdown: "Let us vote."}))(t)
			if err := w.store.SetAnswer(t.Context(), answer.ID, chat.Answer{State: chat.AnswerWriting}); err != nil {
				t.Fatal(err)
			}
			err := shower.ShowPoll(w.as(assistant), answer.ID, chat.NewMessage{Markdown: "Which color?", Poll: &chat.NewPoll{
				Options: []string{"Red", "Green"}, Ballot: ballot,
			}})
			if err != nil {
				t.Fatal(err)
			}
			if err := w.voteAs(w.bob, answer, false, "2"); err != nil {
				t.Fatal(err)
			}
			seen := must(w.service.Message(w.as(w.bob), answer.ID))(t).Interaction
			if seen == nil || seen.Poll == nil || seen.Poll.Ballot != ballot || !seen.Poll.Voted {
				t.Errorf("bob sees %+v, want the answer a poll he voted on", seen)
			}
		})
	}
}
