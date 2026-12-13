// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package redis

import (
	"encoding/json/v2"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// A revision's ask keeps that its draft was read, without the draft, and
// its context: a job that runs again finds it read (commands.open).
func TestARevisionsAskKeepsThatItsDraftWasRead(t *testing.T) {
	t.Parallel()
	in := assistant.CommandAnswer{Request: assistant.CommandRequest{Name: assistant.DraftCommand, Draft: assistant.DraftAsk{
		Instruction: "when am I free?", Context: []assistant.DraftContext{assistant.DraftCalendar}, Read: true,
	}}}
	raw, err := encode(in)
	if err != nil {
		t.Fatal(err)
	}
	var s stored
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	got := s.Draft.ask()
	if !got.Read || got.Text != "" || got.Instruction != "when am I free?" || !slices.Equal(got.Context, in.Request.Draft.Context) {
		t.Errorf("%+v", got)
	}
}
