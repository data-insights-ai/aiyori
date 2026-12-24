// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package upkeep

import (
	"context"
	"log/slog"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/answering"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// tools are what the run may call: it proposes and closes entries of the
// record it read, and reads and edits the one document. None posts,
// reacts, asks or acts later.
func (k *Keeper) tools(ctx context.Context, r runs.Run, j Job, m material, chain runs.Chain) map[string]tools.Tool {
	set := map[string]tools.Tool{
		tools.ProposeTool: tools.Proposing(k.p.Memory, k.p.People, k.p.Chat, tools.ProposingFor{ChannelID: r.ChannelID, Asked: r.RequestedBy},
			func(ctx context.Context, id uuid.UUID) (chat.MessageView, error) {
				msg, err := k.p.Chat.Message(ctx, id)
				if err != nil || msg.ChannelID != r.ChannelID || msg.Deleted() {
					return chat.MessageView{}, tools.ErrOutside
				}
				return msg, nil
			}),
	}
	if len(m.entries) > 0 {
		set[tools.CloseTool] = tools.Closing(k.p.Memory, r.ChannelID, r.RequestedBy, entryIDs(m.entries))
	}
	if j.DocumentID == (uuid.UUID{}) {
		return set
	}
	run := tools.ToolRun{
		RunID: r.ID, AssistantID: r.AssistantID, RequestedBy: r.RequestedBy, ChannelID: r.ChannelID, Trigger: r.Trigger, Payer: r.Payer,
		Audit: k.p.Audit, Chain: chain, Tools: map[string]tools.Tool{},
	}
	if _, err := tools.WithModuleTools(ctx, k.p.ModuleTools, run); err != nil {
		// The record and the digest are kept without the document.
		k.p.Log.LogAttrs(ctx, slog.LevelWarn, "list the document's tools of an upkeep", slog.String("run", r.ID.String()), slog.Any("error", err))
	}
	for _, name := range runs.UpkeepTools {
		if t, ok := run.Tools[name]; ok {
			set[name] = onDocument(t, j.DocumentID)
		}
	}
	return set
}

// whileOpen keeps the calls of set from writing for a run that ended
// meanwhile, as nobody waits for it any more.
func (k *Keeper) whileOpen(id uuid.UUID, set map[string]tools.Tool) map[string]tools.Tool {
	for name, t := range set {
		run := t.Run
		t.Run = func(ctx context.Context, p tools.ToolArgs) (tools.ToolOutput, error) {
			_, open, err := k.open(ctx, id)
			if err != nil {
				return tools.ToolOutput{}, err
			}
			if !open {
				return tools.ToolOutput{}, errEnded
			}
			return run(ctx, p)
		}
		set[name] = t
	}
	return set
}

func entryIDs(entries []memory.Entry) []uuid.UUID {
	out := make([]uuid.UUID, len(entries))
	for i, e := range entries {
		out[i] = e.ID
	}
	return out
}

// onDocument holds t to the document id, whatever another text of the
// conversation names.
func onDocument(t tools.Tool, id uuid.UUID) tools.Tool {
	prepare := t.Prepare
	t.Prepare = func(ctx context.Context, c *runs.ToolCall) (tools.ToolArgs, error) {
		if named, _ := c.Input["documentId"].(string); !strings.EqualFold(named, id.String()) {
			return tools.ToolArgs{}, tools.ErrToolInput
		}
		return prepare(ctx, c)
	}
	return t
}

// lastText is what the model wrote after its last tool call.
func lastText(st *answering.RunState) string {
	text := st.Text.String()
	for _, t := range st.Call.Turns {
		text = strings.TrimPrefix(strings.TrimSpace(text), strings.TrimSpace(t.Text))
	}
	return strings.TrimSpace(text)
}
