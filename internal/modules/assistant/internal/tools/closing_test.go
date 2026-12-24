// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

type closer struct {
	got memory.Closing
	err error
}

func (c *closer) Close(_ context.Context, in memory.Closing) ([]memory.Entry, error) {
	c.got = in
	return make([]memory.Entry, len(in.Entries)), c.err
}

// close_entries closes only entries the run was given, in its channel and
// for its person; what the record refuses the model reads.
func TestCloseEntriesClosesOnlyWhatTheRunRead(t *testing.T) {
	channel, person, known, other := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	c := &closer{}
	tool := Closing(c, channel, person, []uuid.UUID{known})
	call := func(ids ...any) *runs.ToolCall {
		return &runs.ToolCall{Name: CloseTool, Input: map[string]any{"entries": ids}}
	}
	for name, refused := range map[string]*runs.ToolCall{
		"another entry": call(known.String(), other.String()), "none": call(), "no id": call("first"),
	} {
		if _, err := tool.Prepare(t.Context(), refused); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	args, err := tool.Prepare(t.Context(), call(known.String()))
	if err != nil || !slices.Equal(args.Targets, []string{"channels/" + channel.String()}) {
		t.Fatalf("%+v %v", args.Targets, err)
	}
	out, err := tool.Run(t.Context(), args)
	asked := c.got.ChannelID == channel && c.got.For == person && slices.Equal(c.got.Entries, []uuid.UUID{known})
	if err != nil || out.Texts[0] != "1 entries are closed now." || !asked {
		t.Errorf("%+v %v, closed %+v", out, err, c.got)
	}
	c.err = memory.ErrForbidden
	_, err = tool.Run(t.Context(), args)
	if _, ok := errors.AsType[refusal](err); !ok {
		t.Errorf("a refusal reads as %v", err)
	}
}
