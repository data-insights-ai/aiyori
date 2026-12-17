// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// An outside agent's answer and a channel's grant for that agent take the
// invocation's rows and the channel's head in one order: the answer
// closes its invocation and handle and takes the head when it flushes, so
// the grant ends the agent's handles before it posts its line. Posting
// the line first held the head while it waited for the rows, and the
// answer then waited for the head: a deadlock.
func TestAGrantAndAnOutsideAgentsAnswerInOneChannelNeverDeadlock(t *testing.T) {
	w := mentioning(t)
	w.resume()
	if _, err := w.messages.Post(w.ada, w.channel, chat.NewMessage{Markdown: chattest.Mention(w.agent) + " please look"}); err != nil {
		t.Fatal(err)
	}
	agent := w.handing(t)
	w.port.closed, w.port.release = make(chan struct{}), make(chan struct{})
	answered := make(chan error, 1)
	go func() {
		_, err := w.messages.Post(agent.ctx, w.channel, chat.NewMessage{ID: agent.reply, Markdown: "looked"})
		answered <- err
	}()
	<-w.port.closed
	granted := make(chan error, 1)
	go func() {
		_, err := w.s.SetPolicy(w.ada, w.channel, w.agent, invocations.Grant{Reach: invocations.ReachThread})
		granted <- err
	}()
	// The grant waits for the answer's rows.
	testdb.AwaitLockWait(t, w.pool, 1)
	close(w.port.release)
	if err := <-answered; err != nil {
		t.Errorf("the answer: %v", err)
	}
	if err := <-granted; err != nil {
		t.Errorf("the grant: %v", err)
	}
}

// answerer is the agent's call that presents its open invocation's read
// handle, and the reply it answers into.
type answerer struct {
	ctx   context.Context
	reply uuid.UUID
}

// handing hands the agent the read handle of its one open call in w's
// channel, as its envelope does.
func (w *mentionWorld) handing(t *testing.T) answerer {
	t.Helper()
	open, err := w.store.OpenWithoutMembership(t.Context(), w.agent, w.channel)
	if err != nil || len(open) != 1 {
		t.Fatalf("open calls %+v, %v", open, err)
	}
	handed, _, err := w.s.Hand(t.Context(), open[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	p := identity.Principal{UserID: w.agent, Role: identity.RoleMember, KeyID: uuid.NewV7(), Invocation: handed.Token}
	return answerer{ctx: identity.WithPrincipal(t.Context(), p), reply: open[0].ReplyID}
}
