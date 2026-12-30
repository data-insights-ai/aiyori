// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package tools holds the MCP endpoint's task tools: reading and finding
// conversations, people and channels, writing and reacting, a channel's
// record and what acts later, each a few operations of the API that
// httpapi.Ops calls.
package tools

import (
	"context"
	"log/slog"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
)

// taskTools are the tools an agent works with: a task each, names
// instead of ids, compact answers. Each is offered when the contract has
// the operations it needs and listed to a key that may call them;
// describe_api and call_api reach every other operation.
func taskTools(o *ops, logger *slog.Logger, modules []module.MCPTool) []httpapi.TaskTool {
	return slices.Concat(readingTools(o, logger), writingTools(o, logger), workspaceTools(o, logger), workflowTools(o, logger), moduleTools(o, logger, modules))
}

// read are the hints of a tool that changes nothing.
var read = httpapi.Offer{ReadOnly: true, Idempotent: true}

func readingTools(o *ops, logger *slog.Logger) []httpapi.TaskTool {
	return []httpapi.TaskTool{
		{Name: "catch_up", Register: httpapi.Handler(logger, o.catchUp),
			Offer:       withMay(withNeeds(titled(read, "Catch up"), "listMyChannels", "listMessages", "listMyThreads"), lookupOps...),
			Description: "What is unread: per conversation the newest unread messages, and followed threads with unread replies. Marks nothing read."},
		{Name: "list_my_channels", Register: httpapi.Handler(logger, o.listMyChannels),
			Offer:       withMay(withNeeds(titled(read, "List my conversations"), "listMyChannels"), lookupOps...),
			Description: "The conversations the caller is in, channels and direct ones, with unread and mention counts; paged with next_cursor."},
		{Name: "read_conversation", Register: httpapi.Handler(logger, o.readConversation),
			Offer: withMay(withNeeds(titled(read, "Read a conversation"), "listMessages", "listMyChannels"), slices.Concat(lookupOps, []string{"getMessage"})...),
			Description: "Messages of a channel or direct conversation, oldest first: the newest ones, only the unread ones, or those around a message. " +
				"Older pages with cursor. A long text is cut (truncated); call_api getMessage gives it whole."},
		{Name: "read_thread", Register: httpapi.Handler(logger, o.readThread),
			Offer:       withMay(withNeeds(titled(read, "Read a thread"), "getMessage", "listReplies"), lookupOps...),
			Description: "A thread: its first message and its replies, oldest first; older replies with cursor."},
		{Name: "search_messages", Register: httpapi.Handler(logger, o.searchMessages),
			Offer: withMay(withNeeds(titled(read, "Search messages"), "searchMessages"), lookupOps...),
			Description: "Find messages by words and filters (in:#channel, from:@name, after:, before:, on:, has:file, is:thread) " +
				"in the conversations the caller reads, best match first; texts are their documents and the entries of their record with the words."},
		{Name: "search_workspace", Register: httpapi.Handler(logger, o.searchWorkspace),
			Offer: withMay(withNeeds(titled(read, "Search the workspace"), "searchWorkspace"), lookupOps...),
			Description: "Find the messages that answer a question, by meaning and by words, in the conversations everyone who reads the answer may read; " +
				"filters as in search_messages (in:#channel, from:@name, after:, before:, on:). " +
				"texts are the documents and entries of the record with its words. Each result has its message's link: cite every one you use with it."},
		{Name: "search_handbook", Register: httpapi.Handler(logger, o.searchHandbook),
			Offer: withNeeds(titled(read, "Search the handbook"), "searchHandbook"),
			Description: "Find the sections of Aiyori's handbook that answer a question about Aiyori itself: what it can do and how to do " +
				"something in it. The handbook is in English: search with English words, and answer in the language of the person's question. " +
				"Each result has the section's link: link every section you use with it."},
		{Name: "find_person", Register: httpapi.Handler(logger, o.findPerson),
			Offer: withMay(withNeeds(titled(read, "Find a person"), "listDirectory"), lookupOps...),
			Description: "People and assistants whose name, or a word in it, starts with the query, and groups (@backend) by handle or name; " +
				"with how a message mentions each (<@id>, <@group:id>)."},
		{Name: "find_channel", Register: httpapi.Handler(logger, o.findChannel),
			Offer:       withMay(withNeeds(titled(read, "Find a channel"), "listMyChannels"), lookupOps...),
			Description: "Channels the caller is in, and public ones, whose name contains the query; member says whether the caller is in it."},
		{Name: "get_file", Register: httpapi.Handler(logger, o.getFile),
			Offer:       withNeeds(titled(read, "Get a file"), "getAttachmentContent"),
			Description: "A file of a message of a few MiB: its name and type, then the file (an image as an image, any other embedded); a larger one over HTTP."},
		{Name: "read_record", Register: httpapi.Handler(logger, o.readRecord),
			Offer:       withMay(withNeeds(titled(read, "Read a channel's record"), "listChannelEntries", "listMyChannels"), lookupOps...),
			Description: "A channel's decisions, open questions and action items that people confirmed, or with proposed the proposals that wait for them."},
		{Name: "read_question", Register: httpapi.Handler(logger, o.readQuestion),
			Offer: withMay(withNeeds(titled(read, "Read a question asked by webhook"), "getMessage", "listMessages", "listReplies"), lookupOps...),
			Description: "For an agent that Aiyori's webhook called: the message that asked it, whole, with the messages before it that it may read. " +
				"Takes the ids of the request, and its handle where the agent is no member of the conversation. Answer with answer_question."},
		{Name: "describe_api", Register: httpapi.Handler(logger, o.DescribeAPI),
			Offer: titled(read, "Describe the API"),
			Description: "The rest of the API for call_api: without arguments its tags, with tag that tag's operations, " +
				"with operation its description and input schema. Lists only what this key may call."},
	}
}

func writingTools(o *ops, logger *slog.Logger) []httpapi.TaskTool {
	return []httpapi.TaskTool{
		{Name: "send_message", Register: httpapi.Handler(logger, o.sendMessage),
			Offer: withMay(withNeeds(httpapi.Offer{Title: "Send a message"}, "postMessage", "listMyChannels"), targetOps...),
			Description: "Post to a channel (#name or id) or a person (@name: the direct conversation, opened the first time), " +
				"or reply in a thread (thread, with or without to); file_ids attach uploads. Names that match more than one are refused with the candidates."},
		{Name: "answer_question", Register: httpapi.Handler(logger, o.answerQuestion),
			Offer: withNeeds(httpapi.Offer{Title: "Answer a question asked by webhook"}, "postMessage", "getMessage", "getChannel"),
			Description: "For an agent that Aiyori's webhook called: post the answer in the question's thread. Takes the ids of the request with its replyId, " +
				"which a waiting workflow goes on with, and its handle where the agent is no member of the conversation."},
		{Name: "create_poll", Register: httpapi.Handler(logger, o.createPoll), Schema: pollSchema(),
			Offer: withMay(withNeeds(httpapi.Offer{Title: "Create a poll"}, "postMessage", "listMyChannels"), targetOps...),
			Description: "Post a poll in a channel (#name or id), a direct conversation (@name) or a thread: the question and 2 or more options, " +
				"at most the workspace's maximum. One choice, changeable votes and open ballots unless given otherwise; " +
				"closesAt closes it by itself, remindAt reminds those who have not voted once. People vote with answer_form."},
		{Name: "upload_file", Register: httpapi.Handler(logger, o.uploadFile),
			Offer:       withMay(withNeeds(httpapi.Offer{Title: "Upload a file"}, "uploadAttachment", "listMyChannels"), targetOps...),
			Description: "Upload a file of a few MiB (base64; a larger one goes over HTTP) for a conversation; send it with send_message file_ids."},
		{Name: "react", Register: httpapi.Handler(logger, o.react),
			Offer:       withNeeds(httpapi.Offer{Title: "React", Idempotent: true}, "addReaction", "removeReaction"),
			Description: "Add an emoji reaction to a message, or take it back with remove."},
		{Name: "answer_form", Register: httpapi.Handler(logger, o.answerForm),
			Offer: withNeeds(httpapi.Offer{Title: "Answer a form"}, "answerInteraction"),
			Description: "Answer the buttons and form of a message (its form in read_conversation or read_thread): the action of one of its buttons " +
				"and the fields' values by name. Each person answers once; the answer goes to whoever sent the form."},
		{Name: "pin_message", Register: httpapi.Handler(logger, o.pinMessage),
			Offer:       withNeeds(httpapi.Offer{Title: "Pin a message", Idempotent: true}, "pinMessage", "unpinMessage"),
			Description: "Pin a message to its channel, or unpin it with undo."},
		{Name: "save_message", Register: httpapi.Handler(logger, o.saveMessage),
			Offer:       withNeeds(httpapi.Offer{Title: "Save a message", Idempotent: true}, "saveMessage", "unsaveMessage"),
			Description: "Save a message for later, or unsave it with undo."},
		{Name: "edit_message", Register: httpapi.Handler(logger, o.editMessage),
			Offer:       withNeeds(httpapi.Offer{Title: "Edit a message", Idempotent: true}, "editMessage"),
			Description: "Replace the text of one of the caller's messages; the earlier text stays in its history."},
		{Name: "delete_message", Register: httpapi.Handler(logger, o.deleteMessage),
			Offer:       withNeeds(httpapi.Offer{Title: "Delete a message", Destructive: true, Idempotent: true}, "deleteMessage"),
			Description: "Delete a message's text and its history for good; the message stays as deleted."},
		{Name: "set_status", Register: httpapi.Handler(logger, o.setStatus),
			Offer:       withNeeds(httpapi.Offer{Title: "Set my status", Idempotent: true}, "setMyStatus", "clearMyStatus"),
			Description: "Set the caller's status (emoji, text, an end), shown beside their name, or clear it."},
		{Name: "schedule_message", Register: httpapi.Handler(logger, o.scheduleMessage),
			Offer:       withMay(withNeeds(httpapi.Offer{Title: "Schedule a message"}, "scheduleMessage", "listMyChannels"), targetOps...),
			Description: "Send a message later, as send_message does, at a time within a year."},
		{Name: "propose_message", Register: httpapi.Handler(logger, o.proposeMessage),
			Offer: withMay(withNeeds(httpapi.Offer{Title: "Propose a message for my owner to send"}, "proposeMessage", "listMyChannels"), targetOps...),
			Description: "Propose a message, as send_message would send it, for the person who owns this service account: " +
				"they see a private preview and send it as this account, edit it first, or discard it; nothing is posted before. " +
				"Only a person's own service account proposes; at most 20 wait at once."},
	}
}

// workspaceTools start calls in the caller's Google account and act on
// their tasks.
func workspaceTools(o *ops, logger *slog.Logger) []httpapi.TaskTool {
	return []httpapi.TaskTool{
		{Name: "start_call", Register: httpapi.Handler(logger, o.startCall),
			Offer: withMay(withNeeds(httpapi.Offer{Title: "Start a video call", OpenWorld: true}, "createMeetingCall", "listMyChannels"), targetOps...),
			Description: "Start a video call (Google Meet) in the caller's name and post its card with the join link in a conversation or thread. " +
				"409 when the caller has not connected their account at the meeting tool: they connect in the web app's settings, which no key can do."},
		{Name: "remind_me", Register: httpapi.Handler(logger, o.remindMe),
			Offer:       withNeeds(httpapi.Offer{Title: "Remind me"}, "createReminder"),
			Description: "Remind the caller of a message or a text at a time within a year."},
		{Name: "propose_entries", Register: httpapi.Handler(logger, o.proposeEntries),
			Offer: withMay(withNeeds(httpapi.Offer{Title: "Propose entries for a channel's record"},
				"proposeChannelEntries", "listMyChannels", "listDirectory"), lookupOps...),
			Description: "Propose decisions, open questions and action items of a conversation for the channel's record, each linked to the message it comes from. " +
				"People in the channel confirm, edit or reject each; only confirmed ones are kept. " +
				"An action item's owner, or whom a question is asked, by whole name or id; an action item's due date when known."},
		{Name: "call_api", Register: httpapi.Handler(logger, o.CallAPI),
			// An operation can reach outside: an outgoing webhook, a connector.
			Title: "Call an API operation", Destructive: true, OpenWorld: true,
			Description: "Call any operation by name with its arguments (path and query parameters and body, as describe_api gives them). " +
				"The answer is its HTTP status and body, a file as an image or an embedded file; a refusal is an error with the status and problem details."},
	}
}

func titled(o httpapi.Offer, title string) httpapi.Offer {
	o.Title = title
	return o
}

func withNeeds(o httpapi.Offer, needs ...string) httpapi.Offer {
	o.Needs = needs
	return o
}

// withMay adds the operations a tool may call beyond its Needs.
func withMay(o httpapi.Offer, may ...string) httpapi.Offer {
	o.May = may
	return o
}

// ops are the operations the task tools call, with the tools as methods.
type ops struct {
	*httpapi.Ops
}

// All are the task tools, with the modules' declared ones
// (module.MCPTool), on the operations o: httpapi.Tasks.
func All(modules []module.MCPTool) httpapi.Tasks {
	return func(o *httpapi.Ops, logger *slog.Logger) []httpapi.TaskTool {
		return taskTools(&ops{o}, logger, modules)
	}
}

// fetch is httpapi.Fetch on the tools' operations.
func fetch[T any](ctx context.Context, o *ops, name string, args map[string]any) (T, error) {
	return httpapi.Fetch[T](ctx, o.Ops, name, args)
}
