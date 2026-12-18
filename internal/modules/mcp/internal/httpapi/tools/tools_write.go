// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"net/url"
	"strings"

	kitmcp "github.com/bds421/rho-kit/httpx/v2/mcp"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
)

type sendIn struct {
	To             string   `json:"to,omitempty" jsonschema:"#channel or @person (a direct message) or an id; may be left out with thread"`
	Text           string   `json:"text" jsonschema:"required,max=40000,Markdown; a line break is a new line, a blank line parts paragraphs, and each further blank line is an empty line, at most 2 in a row; mention with <@user-id> or <@group:id> (find_person gives them)"`
	Thread         string   `json:"thread,omitempty" jsonschema:"Reply in the thread of this message"`
	AlsoInChannel  bool     `json:"also_in_channel,omitempty" jsonschema:"With thread: show the reply in the channel too"`
	FileIDs        []string `json:"file_ids,omitempty" jsonschema:"max=10,Files from upload_file to the same conversation"`
	IdempotencyKey string   `json:"idempotency_key,omitempty" jsonschema:"max=200,pattern=^[!-~]+$,A key of yours (such as a UUID) that makes a retry of this call safe: the same key and input within 24 hours do it once and answer as the first time"`
}

type sentOut struct {
	ID           string `json:"id,omitempty"`
	Conversation string `json:"conversation,omitempty"`
	ThreadRoot   string `json:"thread_root,omitempty"`
	Note         string `json:"note,omitempty"`
}

// target is the conversation of to, or of the thread's message.
func (l *lookup) target(to, thread string) (api.Channel, error) {
	if to == "" && thread != "" {
		root, err := fetch[api.Message](l.ctx, l.o, "getMessage", map[string]any{"messageId": thread})
		if err != nil {
			return api.Channel{}, err
		}
		to = root.ChannelId.String()
	}
	return l.conversation(to, true)
}

func (o *ops) sendMessage(ctx context.Context, in sendIn) (sentOut, error) {
	ctx = httpapi.WithIdempotencyKey(ctx, in.IdempotencyKey)
	l := newLookup(ctx, o)
	c, err := l.target(in.To, in.Thread)
	if err != nil {
		return sentOut{}, err
	}
	body := map[string]any{"markdown": in.Text}
	if in.Thread != "" {
		body["threadRootId"], body["alsoInChannel"] = in.Thread, in.AlsoInChannel
	}
	if len(in.FileIDs) > 0 {
		body["attachmentIds"] = anys(in.FileIDs)
	}
	m, err := fetch[api.Message](ctx, o, "postMessage", map[string]any{"channelId": c.Id.String(), "body": body})
	if err != nil {
		return sentOut{}, err
	}
	out := sentOut{ID: m.Id.String(), Conversation: l.label(c)}
	if m.ThreadRootId != nil {
		out.ThreadRoot = m.ThreadRootId.String()
	}
	var names []string
	for _, n := range maybe.Value(m.NotAsked) {
		names = append(names, l.name(n.AssistantId.String())+" ("+string(n.Reason)+")")
	}
	if len(names) > 0 {
		out.Note = "mentioned but not asked: " + strings.Join(names, ", ")
	}
	return out, nil
}

// pollIn is create_poll's input: the poll as the built-in assistants'
// tool of the same name takes it (polls.ToolInput), with the conversation
// and thread their run gives, and the caller's key for a retry. Its
// schema is pollSchema.
type pollIn struct {
	To             string   `json:"to,omitempty"`
	Thread         string   `json:"thread,omitempty"`
	IdempotencyKey string   `json:"idempotency_key,omitempty"`
	Question       string   `json:"question"`
	Options        []string `json:"options"`
	Choice         string   `json:"choice,omitempty"`
	Votes          string   `json:"votes,omitempty"`
	Ballot         string   `json:"ballot,omitempty"`
	ClosesAt       string   `json:"closesAt,omitempty"`
	RemindAt       string   `json:"remindAt,omitempty"`
}

// pollSchema is create_poll's input schema: chat's poll (the assistants'
// tool's) with where it goes and the key of a retry.
func pollSchema() map[string]any {
	props := polls.ToolProperties()
	props["to"] = map[string]any{"type": "string", "description": "#channel or @person (a direct message) or an id; may be left out with thread"}
	props["thread"] = map[string]any{"type": "string", "description": "Post the poll in the thread of this message"}
	props["idempotency_key"] = map[string]any{
		"type": "string", "maxLength": 200, "pattern": "^[!-~]+$",
		"description": "A key of yours (such as a UUID) that makes a retry of this call safe: " +
			"the same key and input within 24 hours do it once and answer as the first time",
	}
	return map[string]any{"type": "object", "properties": props, "required": polls.ToolRequired, "additionalProperties": false}
}

func (o *ops) createPoll(ctx context.Context, in pollIn) (sentOut, error) {
	n, err := polls.ToolInput{
		Question: in.Question, Options: in.Options, Choice: in.Choice, Votes: in.Votes, Ballot: in.Ballot, ClosesAt: in.ClosesAt, RemindAt: in.RemindAt,
	}.Message()
	if err != nil {
		return sentOut{}, httpapi.Problem(strings.TrimPrefix(err.Error(), chat.ErrInvalidInput.Error()+": "))
	}
	ctx = httpapi.WithIdempotencyKey(ctx, in.IdempotencyKey)
	l := newLookup(ctx, o)
	c, err := l.target(in.To, in.Thread)
	if err != nil {
		return sentOut{}, err
	}
	poll := map[string]any{"options": anys(in.Options), "multiple": n.Poll.Multiple}
	for key, v := range map[string]string{"votes": in.Votes, "ballot": in.Ballot, "closesAt": in.ClosesAt, "remindAt": in.RemindAt} {
		if v != "" {
			poll[key] = v
		}
	}
	body := map[string]any{"markdown": in.Question, "poll": poll}
	if in.Thread != "" {
		body["threadRootId"] = in.Thread
	}
	m, err := fetch[api.Message](ctx, o, "postMessage", map[string]any{"channelId": c.Id.String(), "body": body})
	if err != nil {
		return sentOut{}, err
	}
	out := sentOut{ID: m.Id.String(), Conversation: l.label(c)}
	if m.ThreadRootId != nil {
		out.ThreadRoot = m.ThreadRootId.String()
	}
	return out, nil
}

type uploadIn struct {
	To      string `json:"to" jsonschema:"required,#channel or @person or an id: where the file will be sent"`
	Name    string `json:"name" jsonschema:"required,min=1,max=255,The file name"`
	Content string `json:"content" jsonschema:"required,The file's bytes in base64"`
}

type uploadOut struct {
	FileID       string `json:"file_id,omitempty"`
	Name         string `json:"name,omitempty"`
	Size         int64  `json:"size,omitzero"`
	Conversation string `json:"conversation,omitempty"`
	Note         string `json:"note,omitempty"`
}

func (o *ops) uploadFile(ctx context.Context, in uploadIn) (uploadOut, error) {
	// The size from the text, before anything is decoded.
	padding := len(in.Content) - len(strings.TrimRight(in.Content, "="))
	if size := base64.StdEncoding.DecodedLen(len(in.Content)) - padding; int64(size) > o.MaxFile {
		return uploadOut{}, httpapi.Problem(fmt.Sprintf("the file is larger than %d bytes, the most a tool call carries; "+
			"upload it over HTTP (POST %s/channels/{channelId}/attachments)", o.MaxFile, httpapi.BasePath))
	}
	l := newLookup(ctx, o)
	c, err := l.conversation(in.To, true)
	if err != nil {
		return uploadOut{}, err
	}
	a, err := fetch[api.Attachment](ctx, o, "uploadAttachment", map[string]any{"channelId": c.Id.String(), "name": in.Name, "content": in.Content})
	if err != nil {
		return uploadOut{}, err
	}
	return uploadOut{FileID: a.Id.String(), Name: a.Name, Size: a.Size, Conversation: l.label(c),
		Note: "send it with send_message file_ids to the same conversation; unsent it is deleted after a day"}, nil
}

type fileIn struct {
	FileID string `json:"file_id" jsonschema:"required,A file's id from a message's files"`
}

type fileOut struct {
	Name        string `json:"name,omitempty"`
	ContentType string `json:"content_type,omitempty"`
}

// getFile answers with the file's name and type as JSON text, then the
// file: an image as an image, a text file as a text resource, any other
// as an embedded resource.
func (o *ops) getFile(ctx context.Context, in fileIn) (kitmcp.Contents, error) {
	rec, err := o.Do(ctx, "getAttachmentContent", map[string]any{"attachmentId": in.FileID})
	if err != nil {
		return nil, err
	}
	if rec.Code() >= 300 {
		return nil, httpapi.RefusalOf("getAttachmentContent", rec)
	}
	res, err := rec.Result()
	if err != nil {
		return nil, err
	}
	meta, err := json.Marshal(fileOut{Name: res.FileName, ContentType: res.ContentType})
	if err != nil {
		return nil, fmt.Errorf("encode the file's name: %w", err)
	}
	uri := "urn:aiyori:attachment:" + url.PathEscape(in.FileID)
	if !res.File {
		return kitmcp.Contents{kitmcp.Text(meta), kitmcp.Resource{URI: uri, MIMEType: res.ContentType, Text: rec.Body.String()}}, nil
	}
	return kitmcp.Contents{kitmcp.Text(meta), rec.Content(res, uri)}, nil
}

type messageIn struct {
	Message string `json:"message" jsonschema:"required,The message's id"`
}

type reactIn struct {
	Message string `json:"message" jsonschema:"required,The message's id"`
	Emoji   string `json:"emoji" jsonschema:"required,min=1,max=64,One emoji as its characters or a custom emoji as :name: (listCustomEmoji)"`
	Remove  bool   `json:"remove,omitempty" jsonschema:"Take the caller's reaction back"`
}

// answerIn answers a message's buttons and form.
type answerIn struct {
	Message string               `json:"message" jsonschema:"required,The message's id"`
	Action  string               `json:"action" jsonschema:"required,The action of one of its buttons"`
	Values  map[string]formValue `json:"values,omitempty" jsonschema:"The fields' answers by their name"`
}

// formValue is one field's answer: text for a TextField, checked for a
// CheckBox, selected option values for a ChoicePicker.
type formValue struct {
	Text     string   `json:"text,omitempty"`
	Checked  bool     `json:"checked,omitempty"`
	Selected []string `json:"selected,omitempty"`
}

func (o *ops) answerForm(ctx context.Context, in answerIn) (doneOut, error) {
	body := map[string]any{"action": in.Action}
	if len(in.Values) > 0 {
		body["values"] = in.Values
	}
	return o.act(ctx, "answerInteraction", map[string]any{"messageId": in.Message, "body": body}, "answered "+in.Action)
}

type toggleIn struct {
	Message string `json:"message" jsonschema:"required,The message's id"`
	Undo    bool   `json:"undo,omitempty" jsonschema:"Unpin or unsave instead"`
}

type editIn struct {
	Message string `json:"message" jsonschema:"required,The message's id"`
	Text    string `json:"text" jsonschema:"required,min=1,max=40000,The new Markdown (a line break is a new line, a blank line parts paragraphs, and each further blank line is an empty line, at most 2 in a row); the old text stays in the history"`
}

type statusIn struct {
	Emoji string `json:"emoji,omitempty" jsonschema:"max=32,One emoji"`
	Text  string `json:"text,omitempty" jsonschema:"max=100,The status text"`
	Until string `json:"until,omitempty" jsonschema:"format=date-time,When it ends (RFC 3339)"`
	Clear bool   `json:"clear,omitempty" jsonschema:"Clear the status instead"`
}

type doneOut struct {
	Done string `json:"done,omitempty"`
}

// act runs one operation whose success is the whole answer.
func (o *ops) act(ctx context.Context, op string, args map[string]any, done string) (doneOut, error) {
	if _, err := fetch[any](ctx, o, op, args); err != nil {
		return doneOut{}, err
	}
	return doneOut{Done: done}, nil
}

func (o *ops) react(ctx context.Context, in reactIn) (doneOut, error) {
	args := map[string]any{"messageId": in.Message, "emoji": in.Emoji}
	if in.Remove {
		return o.act(ctx, "removeReaction", args, "took back "+in.Emoji)
	}
	return o.act(ctx, "addReaction", args, "reacted "+in.Emoji)
}

func (o *ops) pinMessage(ctx context.Context, in toggleIn) (doneOut, error) {
	if in.Undo {
		return o.act(ctx, "unpinMessage", map[string]any{"messageId": in.Message}, "unpinned")
	}
	return o.act(ctx, "pinMessage", map[string]any{"messageId": in.Message}, "pinned")
}

func (o *ops) saveMessage(ctx context.Context, in toggleIn) (doneOut, error) {
	if in.Undo {
		return o.act(ctx, "unsaveMessage", map[string]any{"messageId": in.Message}, "unsaved")
	}
	return o.act(ctx, "saveMessage", map[string]any{"messageId": in.Message}, "saved")
}

func (o *ops) editMessage(ctx context.Context, in editIn) (doneOut, error) {
	return o.act(ctx, "editMessage", map[string]any{"messageId": in.Message, "body": map[string]any{"markdown": in.Text}}, "edited")
}

func (o *ops) deleteMessage(ctx context.Context, in messageIn) (doneOut, error) {
	return o.act(ctx, "deleteMessage", map[string]any{"messageId": in.Message}, "deleted for good")
}

func (o *ops) setStatus(ctx context.Context, in statusIn) (doneOut, error) {
	if in.Clear {
		return o.act(ctx, "clearMyStatus", nil, "status cleared")
	}
	if in.Emoji == "" && in.Text == "" {
		return doneOut{}, httpapi.Problem("give an emoji or a text, or clear")
	}
	body := map[string]any{"emoji": in.Emoji, "text": in.Text}
	if in.Until != "" {
		body["until"] = in.Until
	}
	return o.act(ctx, "setMyStatus", map[string]any{"body": body}, fmt.Sprintf("status set: %s %s", in.Emoji, in.Text))
}

func anys[T any](items []T) []any {
	out := make([]any, len(items))
	for i, v := range items {
		out[i] = v
	}
	return out
}
