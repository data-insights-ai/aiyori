// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// A thread longer than one read says so and where to read on, so the
// assistant never takes the newest replies for the whole thread.
func TestReadThreadTellsOfOlderRepliesAndReadsThem(t *testing.T) {
	a := newAnswers(t)
	_, bobID := a.member()
	dm, _ := a.direct(a.ada, []uuid.UUID{bobID}, "the plan")
	page, err := a.chats.Messages(a.ada, dm, uuid.UUID{}, 1)
	if err != nil || len(page.Items) != 1 {
		t.Fatal(page, err)
	}
	root := page.Items[0].ID
	for i := range 5 {
		if _, err := a.chats.Post(a.ada, dm, chat.NewMessage{Markdown: fmt.Sprintf("reply %d", i), ThreadRootID: root}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.chats.Post(a.ada, dm, chat.NewMessage{Markdown: "summarize " + mention(a.helper.ID)}); err != nil {
		t.Fatal(err)
	}
	next := ""
	for _, want := range []string{"the plan, reply 3, reply 4", "the plan, reply 1, reply 2", "the plan, reply 0"} {
		var got string
		if got, next = a.readThread(dm, root, next); got != want {
			t.Errorf("read %q, want %q", got, want)
		}
	}
	if next != "" {
		t.Errorf("the thread goes on before %q after its first reply", next)
	}
}

// readThread has the helper read two replies of the thread before a
// reply, its newest for none: the texts it gets, and where to read on.
func (a *rig) readThread(dm, root uuid.UUID, before string) (texts, next string) {
	a.t.Helper()
	in := map[string]any{"message": root.String(), "limit": 2}
	if before != "" {
		in["before"] = before
	}
	call := runs.ToolCall{ID: "1", Name: "read_thread", Input: in}
	a.writer = &assistanttest.Writer{Pieces: []string{"Done."}, Rounds: []assistanttest.Round{{Calls: []runs.ToolCall{call}}}}
	if _, err := a.chats.Post(a.ada, dm, chat.NewMessage{Markdown: "go on " + mention(a.helper.ID)}); err != nil {
		a.t.Fatal(err)
	}
	jobs := a.chatStore.Jobs()
	if err := a.answerer().Answer(a.t.Context(), jobs[len(jobs)-1]); err != nil {
		a.t.Fatal(err)
	}
	r := a.writer.Calls()[1].Turns[0].Results[0]
	var got struct {
		Thread       []runs.Line       `json:"thread"`
		OlderReplies map[string]string `json:"olderReplies"`
	}
	if err := json.Unmarshal([]byte(r.Content), &got); err != nil || r.IsError {
		a.t.Fatalf("%+v: %v", r, err)
	}
	said := make([]string, len(got.Thread))
	for i, l := range got.Thread {
		said[i] = l.Text
	}
	return strings.Join(said, ", "), got.OlderReplies["before"]
}
