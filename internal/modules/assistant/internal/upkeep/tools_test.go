// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package upkeep

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/answering"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
)

// A tool of the document takes the channel's alone, whatever the
// conversation talks the model into.
func TestAToolIsHeldToTheOneDocument(t *testing.T) {
	kept := uuid.NewV7()
	tool := onDocument(tools.Tool{Prepare: func(context.Context, *runs.ToolCall) (tools.ToolArgs, error) {
		return tools.ToolArgs{}, nil
	}}, kept)
	for named, want := range map[any]error{
		kept.String(): nil, strings.ToUpper(kept.String()): nil, uuid.NewV7().String(): tools.ErrToolInput, "": tools.ErrToolInput, 7: tools.ErrToolInput,
	} {
		_, err := tool.Prepare(t.Context(), &runs.ToolCall{Input: map[string]any{"documentId": named}})
		if !errors.Is(err, want) {
			t.Errorf("%v: %v, want %v", named, err, want)
		}
	}
}

// The digest is what the model wrote after its last call, not what it said
// on the way there.
func TestTheDigestIsTheLastRoundsText(t *testing.T) {
	st := &answering.RunState{Call: runs.Call{Turns: []runs.Turn{{Text: "Let me see."}, {Text: "One more."}}}}
	st.Text.WriteString("Let me see.\n\nOne more.\n\nWe ship on Friday.")
	if got := lastText(st); got != "We ship on Friday." {
		t.Errorf("digest %q", got)
	}
}

// The first run reads the last days, a later one from the last on.
func TestWhatIsNewStartsAtTheLastRun(t *testing.T) {
	now := time.Now()
	if got := newSince(Job{}, now); !got.Equal(now.Add(-lookback)) {
		t.Errorf("first run from %v", got)
	}
	last := now.Add(-time.Hour)
	if got := newSince(Job{Since: last}, now); !got.Equal(last) {
		t.Errorf("later run from %v", got)
	}
}
