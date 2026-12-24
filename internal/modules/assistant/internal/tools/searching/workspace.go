// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package searching holds the tools that search for a run: the workspace
// (search_workspace) and Aiyori's handbook (search_handbook). It builds
// on the tools package: its ports (Kit) and tool types.
package searching

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
)

// Questions embeds a question to the workspace search; *Workspace
// answers it in the work role.
type Questions interface {
	Question(ctx context.Context, q embeddings.Question) ([]float32, embeddings.SearchModel, chat.AnswerProblem, error)
}

// searchSpec is the tool's name, description and input, those of the MCP
// task tool of the same name (the mcp module).
var searchSpec = runs.ToolSpec{
	Name: tools.SearchTool,
	Description: "Find the messages that answer a question, by meaning and by words, and the documents and entries of the record with its words, " +
		"in the conversations everyone who reads the answer may read; filters as in search_messages (in:#channel, from:@name, after:, before:, on:). " +
		"Each result has its message's link: cite every one you use with it.",
	Schema: tools.ObjectSchema(map[string]any{
		"query": map[string]any{"type": "string", "minLength": 1, "maxLength": 500, "description": "The question, in words, with filters if any"},
		"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": search.MaxWorkspaceHits, "description": "How many messages; 10 when left out"},
	}, "query"),
}

// searchInput is what search_workspace takes.
type searchInput struct {
	Query string `json:"query"`
	Limit int    `json:"limit,omitempty"`
}

// Searching is a run's workspace search: as whom it searches (an
// answer's assistant, a command's caller), within which conversation
// (an answer's; none for a command, which only its caller reads) and
// how its question is paid (the run's own bill).
type Searching struct {
	Search    runs.Searcher
	Questions Questions
	People    runs.Directory
	As        identity.Principal
	within    uuid.UUID
	Bill      embeddings.Question
	// allows holds the documents and entries to the scopes of the API key
	// that asked for an answer (search.WorkspaceQuery.Allows).
	allows func(scope string) bool
}

// Tool is search_workspace for the run. It reads, so an observer's
// answer may call it too; its results pass the run's rules like any.
func (s Searching) Tool() tools.Tool {
	return tools.Tool{
		Spec:  searchSpec,
		Needs: identity.ScopeChatRead,
		Prepare: func(_ context.Context, c *runs.ToolCall) (tools.ToolArgs, error) {
			raw, err := json.Marshal(c.Input)
			if err != nil {
				return tools.ToolArgs{}, tools.ErrToolInput
			}
			var in searchInput
			if json.Unmarshal(raw, &in) != nil || in.Limit < 0 || in.Limit > search.MaxWorkspaceHits {
				return tools.ToolArgs{}, tools.ErrToolInput
			}
			if _, err := search.QuestionText(in.Query); err != nil {
				return tools.ToolArgs{}, tools.ErrToolInput
			}
			return tools.ToolArgs{Input: in, Targets: []string{"workspace"}}, nil
		},
		Run: s.run,
	}
}

// searchHit is one message search_workspace returns, or with a Kind a
// document or an entry of the record (decision, question, actionItem),
// which has no author, and no link without a message.
type searchHit struct {
	Kind    string    `json:"kind,omitempty"`
	Link    string    `json:"link,omitempty"`
	Channel string    `json:"channel"`
	Author  string    `json:"author,omitempty"`
	At      time.Time `json:"at"`
	Text    string    `json:"text"`
}

// maxHitRunes cuts a message's text in a result.
const maxHitRunes = 2000

func (s Searching) run(ctx context.Context, p tools.ToolArgs) (tools.ToolOutput, error) {
	in, ok := p.Input.(searchInput)
	if !ok {
		return tools.ToolOutput{}, tools.ErrToolInput
	}
	ctx = identity.WithPrincipal(ctx, s.As)
	text, _ := search.QuestionText(in.Query)
	q := search.WorkspaceQuery{Q: in.Query, Within: s.within, Limit: in.Limit, Allows: s.allows}
	if text != "" && s.Questions != nil {
		bill := s.Bill
		bill.Text = text
		vector, model, _, err := s.Questions.Question(ctx, bill)
		if err != nil {
			return tools.ToolOutput{}, err
		}
		if vector != nil {
			q.Vector, q.Model = vector, model.Ref()
		}
	}
	page, err := s.Search.SearchWorkspace(ctx, q)
	if err != nil {
		return tools.ToolOutput{}, err
	}
	names := map[uuid.UUID]string{}
	if people, err := s.People.Directory(ctx); err == nil {
		for _, person := range people {
			names[person.ID] = person.DisplayName
		}
	}
	channels := map[uuid.UUID]string{}
	for _, c := range page.Channels {
		channels[c.ID] = channelLabel(c.Channel)
	}
	hits := make([]searchHit, len(page.Items))
	texts := make([]string, len(page.Items))
	for i, r := range page.Items {
		hits[i] = searchHit{
			Link: "/messages/" + r.ID.String(), Channel: channels[r.ChannelID], Author: names[r.AuthorID], At: r.CreatedAt,
		}
		texts[i] = runs.Cut(r.Markdown, maxHitRunes)
	}
	for _, x := range page.Texts {
		h := searchHit{Kind: cmp.Or(x.EntryKind, string(x.Kind)), Channel: channels[x.ChannelID], At: x.At}
		if x.MessageID != (uuid.UUID{}) {
			h.Link = "/messages/" + x.MessageID.String()
		}
		hits = append(hits, h)
		texts = append(texts, runs.Cut(strings.TrimSpace(x.Title+"\n"+x.Text), maxHitRunes))
	}
	byMeaning := q.Vector != nil
	return tools.ToolOutput{Texts: texts, Encode: func(texts []string) (string, error) {
		for i := range hits {
			hits[i].Text = texts[i]
		}
		b, err := json.Marshal(map[string]any{"results": hits, "byMeaning": byMeaning})
		return string(b), err
	}}, nil
}

// channelLabel names a channel as the model reads it: "#name", or
// "direct conversation".
func channelLabel(c chat.Channel) string {
	if c.Name == "" {
		return "direct conversation"
	}
	return "#" + c.Name
}

// citeLink is a Markdown link to a message: to its permalink, relative or
// on any host.
var citeLink = regexp.MustCompile(`\[([^\]\n]*)\]\((?:https?://[^\s)]*)?/messages/([0-9a-fA-F-]{36})\)`)

// Cited keeps the links of text to messages the audience reads now (the
// caller in ctx, or with within everyone in that conversation) and turns
// every other one into its plain text: the permission check at citation,
// after the one at retrieval, so an answer never links a message that
// became unreadable meanwhile. When the check fails, no link stays and the
// error says why: the text is still the answer.
func Cited(ctx context.Context, search runs.Searcher, within uuid.UUID, text string) (string, error) {
	matches := citeLink.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 || search == nil {
		return text, nil
	}
	var ids []uuid.UUID
	for _, m := range matches {
		if id, err := uuid.Parse(m[2]); err == nil {
			ids = append(ids, id)
		}
	}
	citable, failed := search.Citable(ctx, within, ids)
	if failed != nil {
		citable, failed = nil, fmt.Errorf("check the cited messages: %w", failed)
	}
	return citeLink.ReplaceAllStringFunc(text, func(link string) string {
		m := citeLink.FindStringSubmatch(link)
		if id, err := uuid.Parse(m[2]); err == nil && slices.Contains(citable, id) {
			return link
		}
		return m[1]
	}), failed
}

// WithSearch offers an answer search_workspace through k's ports, its
// questions embedded by questions (nil searches by words alone): as the
// assistant (as, which carries the channels of a limited key that asked,
// ADR 0009; allows is what its scopes read), within the answer's conversation, whose every account but its
// assistants must read a hit, and its question paid as the run is billed.
// The conversation's kind tells the side under channel_and_user; one the
// assistant cannot read gets no tool.
func WithSearch(
	ctx context.Context, k *tools.Kit, questions Questions, j chat.AnswerJob, run runs.Run,
	as identity.Principal, allows func(string) bool, set map[string]tools.Tool,
) {
	if k.Search == nil {
		return
	}
	view, err := k.Chat.Channel(assistant.AsAssistant(ctx, j.AssistantID), j.ChannelID)
	if err != nil || view.Encrypted {
		return
	}
	set[tools.SearchTool] = Searching{
		Search: k.Search, Questions: questions, People: k.People, within: j.ChannelID,
		As: as, allows: allows,
		Bill: embeddings.Question{
			PersonID: run.RequestedBy, AssistantID: j.AssistantID, ChannelID: j.ChannelID, Direct: view.Kind == chat.KindDirect,
			Trigger: runs.BilledAs(run),
		},
	}.Tool()
}
