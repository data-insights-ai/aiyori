// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// Accounts rebuild the assistant as it is now; *identity.Service is one.
type Accounts interface {
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
}

// Source runs the tools as the assistant itself, held to the run's own
// conversation: what it may do there is the service's to say, by the
// assistant's membership, the conversation's autonomy and the person it
// works for.
type Source struct {
	Service  *documents.Service
	Accounts Accounts
}

var _ module.AssistantTools = Source{}

// as is ctx of the run's assistant, which reaches the run's conversation
// and those of more alone.
func (s Source) as(ctx context.Context, at module.AssistantToolContext, more ...uuid.UUID) (context.Context, error) {
	p, err := s.Accounts.PrincipalOf(ctx, at.AssistantID, uuid.UUID{})
	if err != nil {
		return nil, err
	}
	p.Channels = append(more, at.ChannelID)
	return identity.WithPrincipal(ctx, p), nil
}

// Tools implements module.AssistantTools: every tool where the assistant
// reads the conversation's documents, none anywhere else, as in an
// end-to-end encrypted one; CreateIn only where a person asks alone.
func (s Source) Tools(ctx context.Context, at module.AssistantToolContext) (module.ToolOffer, error) {
	if at.ChannelID == (uuid.UUID{}) {
		return module.ToolOffer{}, nil
	}
	as, err := s.as(ctx, at)
	if err == nil {
		err = s.Service.Legible(as, at.ChannelID)
	}
	switch {
	case chat.Unreadable(err), errors.Is(err, documents.ErrConflict), errors.Is(err, chat.ErrForbidden), errors.Is(err, identity.ErrNotFound):
		return module.ToolOffer{}, nil
	case err != nil:
		return module.Failed(group, err)
	}
	offer := module.ToolOffer{
		Tools:  []module.AssistantTool{Specs[List], Specs[Read], Specs[Create], Specs[Edit], Specs[Open]},
		Groups: []module.ToolGroup{words},
	}
	if asksAlone(at) {
		offer.Tools, offer.Groups = append(offer.Tools, createIn), append(offer.Groups, elsewhereWords)
	}
	return offer, nil
}

// Call implements module.AssistantTools.
func (s Source) Call(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value) (module.ToolResult, error) {
	call, ok := map[string]func(context.Context, module.AssistantToolContext, jsontext.Value) (any, error){
		List: s.list, Read: s.read, Create: s.create, Edit: s.edit, Open: s.open, CreateIn: s.createIn,
	}[name]
	if !ok || name == CreateIn && !asksAlone(at) {
		return module.ToolResult{}, module.ErrUnknownTool
	}
	as, err := s.as(ctx, at)
	if err != nil {
		return module.ToolResult{}, err
	}
	if err := s.Service.Legible(as, at.ChannelID); err != nil {
		return module.ToolResult{}, problem(err)
	}
	out, err := call(as, at, input)
	if err != nil {
		return module.ToolResult{}, problem(err)
	}
	raw, err := json.Marshal(out)
	return module.ToolResult{Text: string(raw)}, err
}

// problem is err as the model may read it: a refusal of the service names
// a field, a bound or a rule, never a document's text.
func problem(err error) error {
	switch {
	case errors.Is(err, documents.ErrNotFound), chat.Unreadable(err):
		err = errors.New("no such document in this conversation; list_documents names them")
	case errors.Is(err, documents.ErrChanged):
		err = fmt.Errorf("%w; read the document again", err)
	case errors.Is(err, documents.ErrInvalidInput), errors.Is(err, documents.ErrConflict), errors.Is(err, documents.ErrForbidden),
		errors.Is(err, documents.ErrTooMany), errors.Is(err, chat.ErrConflict), errors.Is(err, chat.ErrForbidden):
	default:
		return err
	}
	return &module.ToolProblem{Err: err}
}

// decoded reads a tool's input; the work role checked nothing the api
// relies on.
func decoded[T any](input jsontext.Value) (T, error) {
	var in T
	if err := json.Unmarshal(input, &in, json.RejectUnknownMembers(true)); err != nil {
		return in, fmt.Errorf("%w: the input is not as the tool describes it", documents.ErrInvalidInput)
	}
	return in, nil
}

var uuidPattern = regexp.MustCompile(`[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}`)

// DocumentID is the id in how a tool names a document, by its id or its
// link, whose last id it is; named itself when it holds none.
func DocumentID(named string) string {
	if ids := uuidPattern.FindAllString(named, -1); len(ids) > 0 {
		return ids[len(ids)-1]
	}
	return named
}

// document is the conversation's document a tool names.
func (s Source) document(ctx context.Context, at module.AssistantToolContext, named string) (uuid.UUID, error) {
	id, err := uuid.Parse(DocumentID(named))
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("%w: documentId is no document's id", documents.ErrInvalidInput)
	}
	d, err := s.Service.Document(ctx, id)
	if err == nil && d.ChannelID != at.ChannelID {
		err = documents.ErrNotFound
	}
	return id, err
}

// listed is how many documents list_documents names.
const listed = 50

type listedDocument struct {
	ID        uuid.UUID `json:"documentId"`
	Title     string    `json:"title"`
	UpdatedAt time.Time `json:"updatedAt"`
	// ChannelDocument is the one the channel shows first.
	ChannelDocument bool `json:"channelDocument,omitzero"`
}

func (s Source) list(ctx context.Context, at module.AssistantToolContext, input jsontext.Value) (any, error) {
	if _, err := decoded[struct{}](input); err != nil {
		return nil, err
	}
	page, err := s.Service.List(ctx, at.ChannelID, uuid.UUID{}, listed)
	if err != nil {
		return nil, err
	}
	out := struct {
		Documents []listedDocument `json:"documents"`
		More      bool             `json:"more,omitzero"`
	}{Documents: make([]listedDocument, len(page.Items)), More: page.Next != uuid.UUID{}}
	for i, d := range page.Items {
		out.Documents[i] = listedDocument{ID: d.ID, Title: d.Title, UpdatedAt: d.UpdatedAt, ChannelDocument: d.ChannelDocument}
	}
	return out, nil
}

// maxRead is how much Markdown one read_document answers; the rest is a
// call of its own.
const maxRead = 64 << 10

type readBlock struct {
	Name     string `json:"block"`
	Markdown string `json:"markdown"`
}

// readPart is a part of a document as the model reads it.
type readPart struct {
	ID     uuid.UUID   `json:"documentId"`
	Title  string      `json:"title"`
	Blocks []readBlock `json:"blocks"`
	// Next is the number of the first block that did not fit.
	Next int `json:"next,omitzero"`
}

func (s Source) read(ctx context.Context, at module.AssistantToolContext, input jsontext.Value) (any, error) {
	in, err := decoded[struct {
		DocumentID string `json:"documentId"`
		From       int    `json:"from"`
	}](input)
	if err != nil {
		return nil, err
	}
	id, err := s.document(ctx, at, in.DocumentID)
	if err != nil {
		return nil, err
	}
	t, err := s.Service.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	out, left := readPart{ID: id, Title: t.Title, Blocks: []readBlock{}}, maxRead
	for _, b := range s.Service.Outline(t.Tree) {
		if b.Number < in.From {
			continue
		}
		if len(b.Markdown) > left && len(out.Blocks) > 0 {
			out.Next = b.Number
			break
		}
		if len(b.Markdown) > left {
			b.Markdown = strings.ToValidUTF8(b.Markdown[:left], "") + "\n(cut: the block is longer; do not replace it)"
		}
		left -= len(b.Markdown)
		out.Blocks = append(out.Blocks, readBlock{Name: b.Name, Markdown: b.Markdown})
		if left <= 0 {
			left = 0
		}
	}
	return out, nil
}

// run is the assistant's run as the service judges it: for the person who
// asked, with what it read, which the service reads again.
func run(at module.AssistantToolContext) documents.Run {
	r := documents.Run{
		ID: at.RunID, For: at.PersonID, Material: at.Material, Cause: documents.Cause{WorkflowID: at.WorkflowID, RunDepth: at.RunDepth},
	}
	if at.NoAnswer {
		// The service looks an answer's text up by the run's id.
		r.ID = uuid.UUID{}
	}
	return r
}

// outcome is what became of a text the model wrote.
type outcome struct {
	ID       uuid.UUID `json:"documentId"`
	InEffect bool      `json:"inEffect"`
	// Foreign are the URLs and mentions that made it a suggestion.
	Foreign []string `json:"foreignInput,omitempty"`
	Note    string   `json:"note,omitempty"`
}

func outcomeOf(id uuid.UUID, e documents.Edited) outcome {
	out := outcome{ID: id, InEffect: e.InEffect}
	if e.InEffect {
		return out
	}
	out.Note = "It waits as a suggestion in the document; a person of the conversation accepts or rejects it there. Say so."
	if out.Foreign = values(e.Foreign); len(out.Foreign) > 0 {
		out.Note += " It holds URLs or mentions that no person of the conversation wrote (foreignInput)."
	}
	return out
}

func values(found []foreign.Found) []string {
	var out []string
	for _, f := range found {
		out = append(out, f.Value)
	}
	return out
}

func (s Source) create(ctx context.Context, at module.AssistantToolContext, input jsontext.Value) (any, error) {
	in, err := decoded[struct {
		Title    string `json:"title"`
		Markdown string `json:"markdown"`
	}](input)
	if err != nil {
		return nil, err
	}
	d, wrote, err := s.Service.CreateDocument(ctx, documents.NewDocument{ChannelID: at.ChannelID, Title: in.Title, Markdown: in.Markdown, Run: run(at)})
	if err != nil {
		return nil, err
	}
	return outcomeOf(d.ID, wrote), nil
}

// open is the channel's document, created when there is none.
func (s Source) open(ctx context.Context, at module.AssistantToolContext, input jsontext.Value) (any, error) {
	if _, err := decoded[struct{}](input); err != nil {
		return nil, err
	}
	d, err := s.Service.OpenChannelDocumentIn(ctx, at.ChannelID, run(at))
	if err != nil {
		return nil, err
	}
	return listedDocument{ID: d.ID, Title: d.Title, UpdatedAt: d.UpdatedAt, ChannelDocument: true}, nil
}

func (s Source) edit(ctx context.Context, at module.AssistantToolContext, input jsontext.Value) (any, error) {
	in, err := decoded[struct {
		DocumentID string `json:"documentId"`
		Edits      []struct {
			Op       documents.Op `json:"op"`
			Block    string       `json:"block"`
			Markdown string       `json:"markdown"`
		} `json:"edits"`
	}](input)
	if err != nil {
		return nil, err
	}
	id, err := s.document(ctx, at, in.DocumentID)
	if err != nil {
		return nil, err
	}
	edit := documents.NewEdit{DocumentID: id, Ref: uuid.NewV7(), Edits: make([]documents.BlockEdit, len(in.Edits)), Run: run(at)}
	for i, e := range in.Edits {
		edit.Edits[i] = documents.BlockEdit(e)
	}
	out, err := s.Service.Edit(ctx, edit)
	if err != nil {
		return nil, err
	}
	return outcomeOf(id, out), nil
}
