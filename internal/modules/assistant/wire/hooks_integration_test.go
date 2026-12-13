// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package wire_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/clients/llm"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	assistantpostgres "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// A confirm hook stored by serve holds the work role's tool call until the
// person decides through serve; both logins hold what the way needs.
func TestAConfirmedToolCallRunsOnTheWorkLoginAfterServeDecides(t *testing.T) {
	s := newStack(t)
	general := s.channel(chat.KindPublic, "general", s.helper)
	store := assistantpostgres.NewHooks(s.pool, outbox.NewWriter(outbox.Table(s.pool), nil), s.queue)
	if err := store.InsertHook(t.Context(), hooks.Hook{
		ID: uuid.NewV7(), Scope: hooks.ScopeOrganization, Name: "ask first", Action: hooks.ActionConfirm, Tools: []string{"react"},
		Mode: hooks.ModeActive, CreatedBy: s.adaID(), CreatedAt: time.Now(),
	}, assistant.Event{}); err != nil {
		t.Fatal(err)
	}

	reply := s.answered(general, "<@"+s.helper.String()+"> "+llm.FakeCallReact, uuid.UUID{})
	if reply.Answer.State != chat.AnswerWaiting {
		t.Fatalf("answer %+v", reply.Answer)
	}
	rules := hooks.NewService(hooks.Ports{Store: store, Channels: ruleChannels{s.chats, s.rooms}, Audit: &audittest.Recorder{}})
	pending, err := rules.Confirmations(s.ada)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending %+v: %v", pending, err)
	}
	if _, err := rules.Decide(s.ada, pending[0].ID, pending[0].Call.Hash(), true, false, nil); err != nil {
		t.Fatal(err)
	}
	s.awaitAnswer(reply.Answer.To)

	asked, err := s.chats.Message(s.ada, reply.Answer.To)
	if err != nil || len(asked.Reactions) != 1 || asked.Reactions[0].UserIDs[0] != s.helper {
		t.Errorf("reactions %+v: %v", asked.Reactions, err)
	}
	done, err := s.chats.Message(s.ada, reply.ID)
	if err != nil || done.Answer.State != chat.AnswerDone || done.Markdown != llm.FakeAnswer {
		t.Errorf("answer %+v %q: %v", done.Answer, done.Markdown, err)
	}
	// Taken by the decision's job, the confirmation keeps no rounds.
	if c, err := store.Latest(t.Context(), reply.ID); err != nil || c.State != runs.ConfirmationConfirmed ||
		c.ResumedBy != runs.ResumedByDecision || len(c.Turns) != 0 {
		t.Errorf("confirmation %+v: %v", c, err)
	}

	// Deleting the account drops a waiting call's rounds at once.
	waiting := s.answered(general, "<@"+s.helper.String()+"> "+llm.FakeCallReact, uuid.UUID{})
	if c, err := store.Latest(t.Context(), waiting.ID); err != nil || len(c.Turns) == 0 {
		t.Fatalf("waiting %+v: %v", c, err)
	}
	// The sweep, run by the work role, drops only decided calls' rounds; a
	// waiting one keeps them.
	err = assistantpostgres.NewHooks(s.workPool, outbox.NewWriter(outbox.Table(s.workPool), nil), nil).Prune(t.Context(), time.Time{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if c, err := store.Latest(t.Context(), waiting.ID); err != nil || len(c.Turns) == 0 {
		t.Fatalf("pruned %+v: %v", c, err)
	}
	if err := rules.ErasePerson(t.Context(), s.adaID()); err != nil {
		t.Fatal(err)
	}
	if c, err := store.Latest(t.Context(), waiting.ID); err != nil || len(c.Turns) != 0 || c.Job.RequestedBy != (uuid.UUID{}) {
		t.Errorf("after deletion %+v: %v", c, err)
	}
}

// ruleChannels answers the hooks' questions about channels with chat's
// core (one) and its channels part (a batch).
type ruleChannels struct {
	*ruleCore
	*ruleRooms
}

type (
	ruleCore  = chat.Service
	ruleRooms = channels.Service
)
