// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"maps"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/stepask"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/externalagents"
)

// presenting is chat's invocations port that notes the read handle the
// caller presents whenever chat asks for an agent that is no member,
// which is where the invocations module checks it (Presented).
type presenting struct {
	*chattest.Invocations
	mu        sync.Mutex
	presented []string
}

func (p *presenting) Open(ctx context.Context, agentID, channelID uuid.UUID) ([]chat.Invocation, error) {
	caller, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.presented = append(p.presented, caller.Invocation)
	p.mu.Unlock()
	return p.Invocations.Open(ctx, agentID, channelID)
}

// An outside agent's MCP call hands the read handle it presents in
// Aiyori-Invocation to the operation it calls, where chat asks the
// invocations module about an agent that is no member (ADR 0040); without
// the header it presents none. The module's own tests decide what a
// handle then reads.
func TestAnMCPCallHandsItsReadHandleToTheOperation(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	port := &presenting{Invocations: &chattest.Invocations{}}
	w.app.chats.SetInvocations(port)
	session := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.owner, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	_, key := outsideAgent(t, w, session)
	m, err := w.app.chatParts.Messages.Post(session, w.private, chat.NewMessage{Markdown: "where the agent is no member"})
	if err != nil {
		t.Fatal(err)
	}
	for _, handle := range []string{"", "the-handle"} {
		code, out := w.rpcWith(t, "Bearer "+key, handle, "tools/call", map[string]any{"name": "call_api",
			"arguments": map[string]any{"operation": "getMessage", "arguments": map[string]any{"messageId": m.ID.String()}}})
		result, isResult := out["result"].(map[string]any)
		if code != http.StatusOK || !isResult || toolAnswer(result)["status"] != 404.0 {
			t.Errorf("handle %q: %d %v, want the operation's 404", handle, code, out)
		}
	}
	port.mu.Lock()
	defer port.mu.Unlock()
	if len(port.presented) != 2 || port.presented[0] != "" || port.presented[1] != "the-handle" {
		t.Errorf("the operation saw the handles %q, want none and then the-handle", port.presented)
	}
}

// gated is chat's invocations port that opens a call only to who presents
// its read handle, as the invocations module does (Presented).
type gated struct{ *chattest.Invocations }

func (g gated) Open(ctx context.Context, agentID, channelID uuid.UUID) ([]chat.Invocation, error) {
	caller, err := identity.PrincipalFrom(ctx)
	if err != nil || caller.Invocation != "the-handle" {
		return nil, err
	}
	return g.Invocations.Open(ctx, agentID, channelID)
}

// An agent whose connector sends fixed headers gives the read handle to
// the tools: it reads the question, whole and with the material apart, and
// answers it where it is no member; without the handle it does neither.
func TestAnAgentReadsAndAnswersAQuestionWithTheHandleItWasSent(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	calls := &chattest.Invocations{External: &chat.Grant{Reach: chat.ReachThread}}
	w.app.chats.SetInvocations(gated{calls})
	session := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.owner, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	agent, key := outsideAgent(t, w, session)
	text, err := stepask.Text(agent, "Give titles for {{trigger.text}}", map[string]string{"trigger.text": strings.Repeat("agents ", 500)})
	if err != nil {
		t.Fatal(err)
	}
	m, err := w.app.chatParts.Messages.Post(session, w.private, chat.NewMessage{Markdown: text})
	if err != nil {
		t.Fatal(err)
	}
	if len(calls.Calls) != 1 {
		t.Fatalf("%d calls, want the mention's", len(calls.Calls))
	}
	ids := func(more map[string]any) map[string]any {
		args := map[string]any{"channel_id": w.private.String(), "message_id": m.ID.String()}
		maps.Copy(args, more)
		return args
	}
	reply := calls.Calls[0].ReplyID.String()

	for _, handle := range []string{"", "another"} {
		if got := w.tool(t, key, "read_question", ids(map[string]any{"handle": handle})); got["error"] == nil {
			t.Errorf("read with the handle %q: %v", handle, got)
		}
		if got := w.tool(t, key, "answer_question", ids(map[string]any{"handle": handle, "reply_id": reply, "text": "No"})); got["error"] == nil {
			t.Errorf("answered with the handle %q: %v", handle, got)
		}
	}
	got := w.tool(t, key, "read_question", ids(map[string]any{"handle": "the-handle"}))
	question, _ := got["question"].(map[string]any)
	material, _ := got["material"].(map[string]any)
	if question["text"] != "Give titles for {{trigger.text}}" || material["trigger.text"] != strings.Repeat("agents ", 500) {
		t.Errorf("read %v", got)
	}
	answered := w.tool(t, key, "answer_question", ids(map[string]any{"handle": "the-handle", "reply_id": reply, "text": "Three titles"}))
	if answered["id"] != reply || answered["thread_root"] != m.ID.String() {
		t.Errorf("answered %v, want the reply %s in the question's thread", answered, reply)
	}
	if len(calls.Ended) != 1 {
		t.Errorf("the answer ended %d calls, want 1", len(calls.Ended))
	}
}

// An answer sent again with its idempotency key, after a lost response,
// gets the first one, though the handle ended with it: the question's
// thread is never part of what is sent.
func TestAnAnswerSentAgainIsTheFirst(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	calls := &chattest.Invocations{External: &chat.Grant{Reach: chat.ReachThread}}
	w.app.chats.SetInvocations(gated{calls})
	session := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.owner, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	agent, key := outsideAgent(t, w, session)
	root, err := w.app.chatParts.Messages.Post(session, w.private, chat.NewMessage{Markdown: "titles"})
	if err != nil {
		t.Fatal(err)
	}
	m, err := w.app.chatParts.Messages.Post(session, w.private,
		chat.NewMessage{Markdown: "<@" + agent.String() + "> which one?", ThreadRootID: root.ID})
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"channel_id": w.private.String(), "message_id": m.ID.String(), "handle": "the-handle",
		"reply_id": calls.Calls[0].ReplyID.String(), "text": "The first", "idempotency_key": "once"}
	first := w.tool(t, key, "answer_question", args)
	if first["thread_root"] != root.ID.String() {
		t.Errorf("answered %v, want it in the thread", first)
	}
	for range 5 { // the body is written anew each time
		if again := w.tool(t, key, "answer_question", args); again["id"] != first["id"] {
			t.Errorf("again %v, want the first, %v", again, first)
		}
	}
	delete(args, "reply_id")
	delete(args, "text")
	delete(args, "idempotency_key")
	if got := w.tool(t, key, "read_question", args); got["error"] == nil {
		t.Errorf("the handle still reads after the answer: %v", got)
	}
}

// An agent that was made a member after it was asked still answers under
// its replyId, and still in the question's thread.
func TestAnAgentAddedMeanwhileAnswersInTheThread(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	calls := &chattest.Invocations{External: &chat.Grant{Reach: chat.ReachThread}}
	w.app.chats.SetInvocations(gated{calls})
	session := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.owner, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	agent, key := outsideAgent(t, w, session)
	m, err := w.app.chatParts.Messages.Post(session, w.private, chat.NewMessage{Markdown: "<@" + agent.String() + "> which title?"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.app.chatParts.Channels.AddMember(session, w.private, agent); err != nil {
		t.Fatal(err)
	}
	answered := w.tool(t, key, "answer_question", map[string]any{"channel_id": w.private.String(), "message_id": m.ID.String(),
		"handle": "the-handle", "reply_id": calls.Calls[0].ReplyID.String(), "text": "The first"})
	if answered["thread_root"] != m.ID.String() {
		t.Errorf("answered %v, want it in the question's thread", answered)
	}
}

// A member answers with the same tool, in the question's thread, and reads
// what was written before it, not after.
func TestAMemberAnswersAQuestionInItsThread(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	session := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.owner, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	agent, key := outsideAgent(t, w, session)
	if _, err := w.app.chatParts.Channels.AddMember(session, w.private, agent); err != nil {
		t.Fatal(err)
	}
	var posted []chat.MessageView
	for _, text := range []string{"before", "<@" + agent.String() + "> which title?", "after"} {
		m, err := w.app.chatParts.Messages.Post(session, w.private, chat.NewMessage{Markdown: text})
		if err != nil {
			t.Fatal(err)
		}
		posted = append(posted, m)
	}
	args := map[string]any{"channel_id": w.private.String(), "message_id": posted[1].ID.String()}
	got := w.tool(t, key, "read_question", args)
	question, _ := got["question"].(map[string]any)
	before, _ := got["before"].([]any)
	if question["text"] != "which title?" || len(before) == 0 || before[len(before)-1].(map[string]any)["text"] != "before" {
		t.Errorf("read %v", got)
	}
	elsewhere := map[string]any{"channel_id": w.other.String(), "message_id": args["message_id"], "text": "The first"}
	if got := w.tool(t, key, "answer_question", elsewhere); got["error"] == nil {
		t.Errorf("answered a question of another channel: %v", got)
	}
	delete(elsewhere, "text")
	if got := w.tool(t, key, "read_question", elsewhere); got["error"] == nil {
		t.Errorf("read a question of another channel: %v", got)
	}
	args["text"] = "The first"
	if answered := w.tool(t, key, "answer_question", args); answered["thread_root"] != posted[1].ID.String() {
		t.Errorf("answered %v, want it in the question's thread", answered)
	}
}

// outsideAgent is a personal agent of the world's owner and a key of it.
func outsideAgent(t *testing.T, w keyWorld, session context.Context) (uuid.UUID, string) {
	t.Helper()
	agent, err := w.app.parts.ServiceAccounts.CreateServiceAccount(session, externalagents.NewServiceAccount{DisplayName: "Helper", Personal: new(true)})
	if err != nil {
		t.Fatal(err)
	}
	key, err := w.app.parts.ServiceAccounts.CreateServiceAccountKey(session, agent.ID,
		identity.NewAPIKey{Name: "helper", Scopes: []string{identity.ScopeChatRead, identity.ScopeChatWrite}})
	if err != nil {
		t.Fatal(err)
	}
	return agent.ID, key.Token
}
