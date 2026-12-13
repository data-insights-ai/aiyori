// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// streamed has the assistant answer j with pieces, the text streamed
// with a write after each, and returns the stored answer's text.
func (r *remembering) streamed(t *testing.T, j chat.AnswerJob, pieces ...string) string {
	t.Helper()
	r.limits.FlushEvery = 0
	r.writer = &assistanttest.Writer{Pieces: pieces, Usage: runs.Usage{Model: "claude-sonnet-5-5", InputTokens: 10, OutputTokens: 2}}
	if err := r.answerer().Answer(t.Context(), j); err != nil {
		t.Fatalf("answer: %v", err)
	}
	return r.reply(j).Markdown
}

// An assistant mentions a member of its conversation by the ref it
// writes: the answer, streamed, stores their mention, which counts and
// notifies them like a person's. Someone outside the conversation, a ref
// of nobody, the channel and code stay text. The system prompt says how.
func TestAnAnswerMentionsAMember(t *testing.T) {
	r := newRemembering(t)
	_, bobID := r.namesake("Bob", "Design")
	_, olgaID := r.member()
	bob, olga := "<@"+runs.RefOf(r.general, bobID)+">", "<@"+runs.RefOf(r.general, olgaID)+">"
	j := r.ask(mention(r.helper.ID)+" who reviews?", uuid.UUID{})
	r.chatStore.Notices()
	got := r.streamed(t, j, "Ask <@", runs.RefOf(r.general, bobID)+">, not "+olga+" or <@p-0000000000>; <@channel>", " and `"+bob+"`.")
	want := "Ask <@" + bobID.String() + ">, not someone or <@p-0000000000>; @channel and `" + bob + "`."
	if got != want {
		t.Errorf("answer %q, want %q", got, want)
	}
	if ids, err := r.chatStore.MentionsOfMessage(t.Context(), j.ReplyID); err != nil || !slices.Equal(ids, []uuid.UUID{bobID}) {
		t.Errorf("mentions %v (%v), want bob", ids, err)
	}
	told := false
	for _, n := range r.chatStore.Notices() {
		if q, ok := n.(notify.Request); ok && q.ID == notify.DerivedID(j.ReplyID, "mention", bobID) {
			told = true
		}
	}
	if !told {
		t.Error("bob is not told of the mention")
	}
	if !strings.Contains(r.writer.Calls()[0].System, `write "<@ref>" with their ref`) {
		t.Error("the system prompt does not say how to mention someone")
	}
}

// A mention notifies, so an answer asked with a key that may not write
// in chat mentions nobody: it names them.
func TestAKeyThatMayNotWriteMakesNoMention(t *testing.T) {
	r := newRemembering(t)
	_, bobID := r.namesake("Bob", "Design")
	j := r.ask(mention(r.helper.ID)+" who reviews?", uuid.UUID{})
	_, j.KeyID = r.storedKey(r.ada, identity.ScopeChatRead)
	if got := r.streamed(t, j, "Ask <@"+runs.RefOf(r.general, bobID)+">."); got != "Ask Bob." {
		t.Errorf("answer %q", got)
	}
	if ids, _ := r.chatStore.MentionsOfMessage(t.Context(), j.ReplyID); len(ids) != 0 {
		t.Errorf("mentions %v", ids)
	}
}

// The mentions are read in the text as it is stored: a citation the
// assistant may not keep loses its link, which can end a code span, and a
// token that was code before is read as text then, here of someone
// outside the conversation, who is named.
func TestAnAnswerReadsMentionsAfterItsCitations(t *testing.T) {
	r := newRemembering(t)
	r.search = r.chats
	_, olgaID := r.member()
	j := r.ask(mention(r.helper.ID)+" who reviews?", uuid.UUID{})
	got := r.streamed(t, j, "x ``[`](/messages/00000000-0000-0000-0000-000000000000) "+mention(olgaID)+" `` ``")
	if ids, _ := r.chatStore.MentionsOfMessage(t.Context(), j.ReplyID); len(ids) != 0 || got != "x ``` someone `` ``" {
		t.Errorf("answer %q mentions %v", got, ids)
	}
}
