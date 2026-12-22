// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package tools holds the assistants' built-in tools: reading a thread and
// reacting, the record's proposals, what acts later, skills and their
// scripts, the browser, forms, connectors and their long jobs. The
// answer loop (answering) offers them through Kit and runs their calls.
// The search tools are the sub-package searching's.
//
// The connectors' and modules' tools are loaded on demand (docs/explanation/connectors.md):
// ondemand.go holds find_tools, load_tools and call_tool and what a run
// loaded, offering.go what the model is offered and the filters by the
// asker's key and a visitor, index.go the run's connector index.
package tools

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// The search tools' names; the tools themselves are the searching
// package's, which builds on this one.
const (
	// SearchTool finds messages in the workspace for an answer.
	SearchTool = "search_workspace"
	// HandbookTool answers questions about Aiyori itself.
	HandbookTool = "search_handbook"
)

// Kit builds a run's built-in tools on the ports they act through. Each
// tool runs as the assistant through the chat service and only in the
// conversation that asked (add-assistant-tool).
type Kit struct {
	KitPorts
}

// KitPorts are what the tools act through.
type KitPorts struct {
	Chat     runs.Conversations
	People   runs.Directory
	Accounts assistant.Accounts
	Skills   runs.Skills
	// SkillProposals keeps what a run proposes of skills; nil offers no
	// propose_skill.
	SkillProposals runs.SkillProposals
	Connectors     runs.Connectors
	Reminders      Reminders
	Later          Later
	Memory         Memory
	// Polls posts create_poll's polls; nil offers no create_poll.
	Polls         Polls
	LongJobs      runs.LongJobQueue
	Confirmations runs.Confirmations
	SandboxRuns   sandbox.SandboxRuns
	Sandbox       sandbox.SandboxLimits
	Browser       runs.Browser
	// Workspace reaches the conversations' workspaces through the api;
	// nil offers none of their tools (docs/explanation/agent-tools.md#the-workspace). Command is what one run
	// of a command needs (SANDBOX_COMMAND_*).
	Workspace Workspace
	Command   runs.Resources
	// Fetcher reads web pages and Searcher searches the web; nil offers
	// neither web_fetch nor web_search.
	Fetcher  WebFetcher
	Searcher WebSearcher
	// Search is the workspace search an answer cites through.
	Search runs.Searcher
	Limits runs.Limits
	Now    func() time.Time
	// Roster names the people of a channel by ref as the prompt does, and
	// CloseQuietly closes an answer a long job ended; the answer loop
	// sets both.
	Roster       func(ctx context.Context, channelID uuid.UUID) (runs.Roster, error)
	CloseQuietly func(ctx context.Context, replyID uuid.UUID, answer chat.Answer) error
}

// NewKit returns the tools on p.
func NewKit(p KitPorts) *Kit { return &Kit{KitPorts: p} }

// notHeld refuses what everyone in the conversation would see, such as a
// reaction, from a run whose answer replyID is held for the person who
// asked (chat's Answer.HeldFor): it read their own data, and even the
// choice of an emoji can carry it.
func (a *Kit) notHeld(ctx context.Context, replyID uuid.UUID) error {
	m, err := a.Chat.Message(ctx, replyID)
	if err != nil {
		return err
	}
	if m.Answer.HeldFor != (uuid.UUID{}) {
		return refusal{"Not done: your answer is held for the person who asked, who sees it first, as it used their own data; everyone would see this."}
	}
	return nil
}
