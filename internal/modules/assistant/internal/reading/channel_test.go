// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// said is a channel's messages, listed as chat lists them: a reply also
// sent to the channel there and in its thread.
type said struct {
	Conversations
	all []chat.MessageView
}

func (s *said) list(before uuid.UUID, limit int, in func(chat.MessageView) bool) (chat.Page[chat.MessageView], error) {
	var page chat.Page[chat.MessageView]
	for _, m := range slices.Backward(s.all) {
		if !in(m) || m.ID.Compare(before) >= 0 {
			continue
		}
		if len(page.Items) == limit {
			page.Next = page.Items[limit-1].ID
			break
		}
		page.Items = append(page.Items, m)
	}
	return page, nil
}

func (s *said) Messages(_ context.Context, _, before uuid.UUID, limit int) (chat.Page[chat.MessageView], error) {
	return s.list(before, limit, func(m chat.MessageView) bool { return !m.Reply() || m.AlsoInChannel })
}

func (s *said) Replies(_ context.Context, root, before uuid.UUID, limit int) (chat.Page[chat.MessageView], error) {
	return s.list(before, limit, func(m chat.MessageView) bool { return m.ThreadRootID == root })
}

// post adds a message, a reply in the thread of root unless that is zero.
func (s *said) post(text string, root uuid.UUID) uuid.UUID {
	m := chat.MessageView{ID: uuid.NewV7(), ThreadRootID: root, Markdown: text}
	for i := range s.all {
		if s.all[i].ID == root {
			s.all[i].Thread.Replies++
		}
	}
	s.all = append(s.all, m)
	return m.ID
}

func (s *said) read(t *testing.T, limit int) ([]runs.Line, bool) {
	t.Helper()
	r := channelRead{chat: s, limit: limit, taken: map[uuid.UUID]bool{}}
	if err := r.back(t.Context(), uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	return r.newest()
}

// A channel is read back over its pages and its threads', in the order of
// time, each reply with its thread.
func TestAChannelIsReadWithItsThreadsOverSeveralPages(t *testing.T) {
	var s said
	first := s.post("first", uuid.UUID{})
	for i := range 2*pageSize + 5 {
		s.post(fmt.Sprintf("message %d", i), uuid.UUID{})
	}
	for i := range pageSize + 5 {
		s.post(fmt.Sprintf("reply %d", i), first)
	}
	lines, cut := s.read(t, 1_000_000)
	if len(lines) != len(s.all) || cut {
		t.Fatalf("%d of %d lines, cut %v", len(lines), len(s.all), cut)
	}
	if !slices.IsSortedFunc(lines, func(x, y runs.Line) int { return cmp.Compare(x.ID, y.ID) }) {
		t.Error("not in the order of time")
	}
	last := lines[len(lines)-1]
	if lines[0].Text != "first" || lines[0].Thread != "" || last.Text != fmt.Sprintf("reply %d", pageSize+4) || last.Thread != first.String() {
		t.Errorf("from %+v to %+v", lines[0], last)
	}
}

// A reply also sent to the channel is listed twice and read once, in its
// thread: it costs once too.
func TestAReplyAlsoSentToTheChannelIsReadOnce(t *testing.T) {
	var s said
	root := s.post("root", uuid.UUID{})
	s.post("both", root)
	s.all[1].AlsoInChannel = true
	r := channelRead{chat: &s, limit: 1000, taken: map[uuid.UUID]bool{}}
	if err := r.back(t.Context(), uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	lines, cut := r.newest()
	if len(lines) != 2 || cut || lines[1].Text != "both" || lines[1].Thread != root.String() {
		t.Fatalf("read %+v, cut %v", lines, cut)
	}
	if want := runs.Tokens(lines[0]) + runs.Tokens(lines[1]); r.used != want || r.read != 2 {
		t.Errorf("counted %d tokens of %d messages, want %d of 2", r.used, r.read, want)
	}
}

// What does not fit is the oldest, and the read says that it is missing;
// messages that cost nothing end it too.
func TestAChannelTooLongIsCutAtItsOldest(t *testing.T) {
	var s said
	old := s.post(strings.Repeat("old ", 200), uuid.UUID{})
	s.post("an old answer", old)
	kept := s.post("new", uuid.UUID{})
	s.post("a new answer", kept)
	lines, cut := s.read(t, 120)
	texts := make([]string, len(lines))
	for i, l := range lines {
		texts[i] = l.Text
	}
	if !cut || !slices.Equal(texts, []string{"new", "a new answer"}) {
		t.Errorf("read %q, cut %v", texts, cut)
	}
	s = said{}
	for range maxChannelMessages + 1 {
		s.post("", uuid.UUID{})
	}
	if lines, cut := s.read(t, 1000); len(lines) != 0 || !cut {
		t.Errorf("%d lines of empty messages, cut %v", len(lines), cut)
	}
}
