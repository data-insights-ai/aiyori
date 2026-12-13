// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
)

// storedKey is ctx's account calling with a new API key of scopes that
// identity keeps, so the work rebuilds it, in an operation of the first.
func (h *harness) storedKey(ctx context.Context, scopes ...string) (context.Context, uuid.UUID) {
	h.t.Helper()
	return h.limitedKey(ctx, nil, scopes...)
}

// limitedKey is storedKey for a key limited to channels (ADR 0009); nil
// reaches every channel.
func (h *harness) limitedKey(ctx context.Context, channels []uuid.UUID, scopes ...string) (context.Context, uuid.UUID) {
	h.t.Helper()
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		h.t.Fatal(err)
	}
	now := time.Now()
	key := identity.APIKey{ID: uuid.NewV7(), UserID: p.UserID, Name: "agent", Scopes: scopes, Channels: channels, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	if err := h.accounts.InsertAPIKey(h.t.Context(), key); err != nil {
		h.t.Fatal(err)
	}
	p.SessionID, p.KeyID, p.Scopes, p.Channels = uuid.UUID{}, key.ID, scopes, channels
	return identity.WithPrincipal(ctx, p.ForOperation(scopes[0])), key.ID
}

func (h *harness) revoke(ctx context.Context, keyID uuid.UUID) {
	h.t.Helper()
	p, _ := identity.PrincipalFrom(ctx)
	if err := h.accounts.RevokeAPIKey(h.t.Context(), keyID, p.UserID, time.Now()); err != nil {
		h.t.Fatal(err)
	}
}

// A command run with an API key does no more than the key may: /decisions
// with a key that only reads cannot propose entries, so writes nothing.
func TestAReadingKeysCommandCannotWrite(t *testing.T) {
	r := newRemembering(t)
	r.markDefault(r.admin, r.helper.ID, true)
	said := r.post(r.ada, r.general, "We release on Monday")
	propose := runs.ToolCall{ID: "c1", Name: "propose_entries", Input: map[string]any{"entries": []any{
		map[string]any{"kind": "decision", "text": "We release on Monday", "message": said.ID.String()},
	}}}
	r.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{propose}}}
	key, _ := r.storedKey(r.ada, identity.ScopeIntegrationsWrite, identity.ScopeChatRead, identity.ScopeIdentityRead)
	got, ok, err := r.run(key, r.general, module.SlashRun{Name: "decisions"})
	if err != nil || !ok || got.Problem != "" {
		t.Fatalf("run = %+v, %v, %v", got, ok, err)
	}
	if c := r.writer.Calls()[0]; offersTool(c, "propose_entries") {
		t.Fatalf("a reading key's command offers %+v", c.Tools)
	}
	if proposals := r.proposals(); len(proposals) != 0 {
		t.Fatalf("a reading key's command proposed %+v", proposals)
	}
	writing, _ := r.storedKey(r.ada, identity.ScopeIntegrationsWrite, identity.ScopeChatRead, identity.ScopeIdentityRead, identity.ScopeMemoryWrite)
	before := len(r.writer.Calls())
	if _, _, err := r.run(writing, r.general, module.SlashRun{Name: "decisions"}); err != nil {
		t.Fatal(err)
	}
	if c := r.writer.Calls()[before]; !offersTool(c, "propose_entries") {
		t.Errorf("a key that writes the record is not offered propose_entries: %+v", c.Tools)
	}
}

// A command whose key does not read the channel, or was revoked before
// its job ran, answers noAccess without calling a model.
func TestACommandStopsWithItsKey(t *testing.T) {
	r := newRemembering(t)
	r.markDefault(r.admin, r.helper.ID, true)
	r.post(r.ada, r.general, "We release on Monday")
	blind, _ := r.storedKey(r.ada, identity.ScopeIntegrationsWrite, identity.ScopeIdentityRead)
	r.hold = true
	revoked, keyID := r.storedKey(r.ada, identity.ScopeIntegrationsWrite, identity.ScopeChatRead, identity.ScopeIdentityRead)
	var results []module.SlashResult
	for _, ctx := range []context.Context{blind, revoked} {
		got, ok, err := r.run(ctx, r.general, module.SlashRun{Name: "catchup"})
		if err != nil || !ok {
			t.Fatalf("run = %+v, %v, %v", got, ok, err)
		}
		results = append(results, got)
	}
	r.revoke(r.ada, keyID)
	r.work()
	for i, got := range results {
		answer, err := r.answerOf(r.ada, got)
		if err != nil || answer.Problem != chat.ProblemNoAccess {
			t.Errorf("command %d: %+v, %v", i, answer, err)
		}
	}
	if calls := r.writer.Calls(); len(calls) != 0 {
		t.Errorf("a model was called: %d", len(calls))
	}
}

// An answer asked with an API key keeps it: the tools the key may not use
// are not offered, and once the key is revoked its queued answer and the
// follow-up it set end without a run.
func TestAnAnswerKeepsTheKeyThatAskedIt(t *testing.T) {
	l := newLater(t)
	key, keyID := l.storedKey(l.ada, identity.ScopeChatWrite, identity.ScopeChatRead, identity.ScopeAssistantWrite)
	if _, err := l.chats.Post(key, l.general, chat.NewMessage{Markdown: mention(l.helper.ID) + " check back at ten"}); err != nil {
		t.Fatal(err)
	}
	j := l.chatStore.Jobs()[0]
	if j.KeyID != keyID {
		t.Fatalf("job %+v", j)
	}
	calls := l.answerWith(j, runs.ToolCall{ID: "c1", Name: "schedule_followup", Input: map[string]any{
		"at": "2026-11-27T10:00:00Z", "instruction": "Check again.",
	}})
	if offersTool(calls[0], "create_reminder") || !offersTool(calls[0], "schedule_followup") || offersTool(calls[0], "propose_entries") {
		t.Fatalf("tools %+v", calls[0].Tools)
	}
	l.confirm(l.ada, j)

	if _, err := l.chats.Post(key, l.general, chat.NewMessage{Markdown: mention(l.helper.ID) + " and once more"}); err != nil {
		t.Fatal(err)
	}
	queued := l.chatStore.Jobs()[0]
	l.revoke(l.ada, keyID)
	if calls := l.answerWith(queued); len(calls) != 0 {
		t.Fatalf("a revoked key's answer called the model: %+v", calls)
	}
	if got := l.reply(queued); got.Answer.Problem != chat.ProblemNoAccess {
		t.Errorf("a revoked key's answer: %+v", got.Answer)
	}
	if woken := l.due(time.Date(2026, 11, 27, 10, 1, 0, 0, time.UTC)); len(woken) != 0 {
		t.Errorf("a revoked key's follow-up woke %+v", woken)
	}
}

// keyAsks posts text in channel with key and returns the answer's job.
func (a *rig) keyAsks(key context.Context, channel uuid.UUID, text string) chat.AnswerJob {
	a.t.Helper()
	if _, err := a.chats.Post(key, channel, chat.NewMessage{Markdown: text}); err != nil {
		a.t.Fatal(err)
	}
	return a.chatStore.Jobs()[0]
}

// An answer asked with a key that does not read the channel closes with
// noAccess without calling a model.
func TestAKeysAnswerNeedsChatRead(t *testing.T) {
	a := newAnswers(t)
	key, _ := a.storedKey(a.ada, identity.ScopeChatWrite)
	j := a.keyAsks(key, a.general, mention(a.helper.ID)+" summarize")
	if calls := a.answerWith(j); len(calls) != 0 {
		t.Fatalf("a model was called: %+v", calls)
	}
	if got := a.reply(j); got.Answer.Problem != chat.ProblemNoAccess {
		t.Errorf("answer %+v", got.Answer)
	}
}

// An answer asked with a key reads the person's memory only with
// memory:read, and lists skills only with skill:read.
func TestAKeysAnswerReadsMemoryAndSkillsOnlyWithTheirScopes(t *testing.T) {
	r := newRemembering(t)
	mine := r.create(r.ada, assistant.OwnerMe, "Mine")
	if _, err := r.parts.Notes.AddNote(r.ada, mine.ID, "I prefer answers in German"); err != nil {
		t.Fatal(err)
	}
	r.withSkill(r.ada, skills.ScopePerson, uuid.Nil(), "my-notes", "Answer in French.")
	direct, err := r.chats.OpenDirect(r.ada, []uuid.UUID{mine.ID})
	if err != nil {
		t.Fatal(err)
	}
	narrow, _ := r.storedKey(r.ada, identity.ScopeChatWrite, identity.ScopeChatRead)
	calls := r.answerWith(r.keyAsks(narrow, direct.ID, "hello"))
	if strings.Contains(promptOf(calls[0]), "German") || strings.Contains(calls[0].System, "my-notes") || offersTool(calls[0], "read_skill") {
		t.Errorf("a key without memory:read or skill:read: system %q, prompt %s", calls[0].System, promptOf(calls[0]))
	}
	wide, _ := r.storedKey(r.ada, identity.ScopeChatWrite, identity.ScopeChatRead, identity.ScopeMemoryRead, identity.ScopeSkillRead)
	calls = r.answerWith(r.keyAsks(wide, direct.ID, "hello again"))
	if !strings.Contains(promptOf(calls[0]), "German") || !strings.Contains(calls[0].System, "my-notes") {
		t.Errorf("a key with memory:read and skill:read: system %q, prompt %s", calls[0].System, promptOf(calls[0]))
	}
}
