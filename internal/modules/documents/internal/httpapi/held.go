// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"iter"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// Held is the documents' part of a legal hold's export (module.Held): each
// document the hold covers as it is, with every version, commit and edit of automation kept.
type Held struct{ service *documents.Service }

// NewHeld builds it on service.
func NewHeld(service *documents.Service) Held { return Held{service: service} }

var _ module.Held = Held{}

// HeldLine is one line of a conversation's documents-NNNNN.jsonl; Type says
// whether it is a document as it is now, a version kept of it, a commit or an edit
// of automation (edit).
type HeldLine struct {
	Type       string    `json:"type"`
	DocumentID uuid.UUID `json:"documentId"`
	Version    int       `json:"version"`
	// At is when the text or the commit was written.
	At time.Time `json:"at"`

	// Of a document.
	MessageID uuid.UUID     `json:"messageId,omitzero"`
	Title     string        `json:"title,omitempty"`
	CreatedBy uuid.UUID     `json:"createdBy,omitzero"`
	CreatedAt time.Time     `json:"createdAt,omitzero"`
	UpdatedBy uuid.UUID     `json:"updatedBy,omitzero"`
	Comments  []HeldComment `json:"comments,omitempty"`

	// Of a document and a version: Authors are who wrote in the version
	// since the one before, Content the editor's tree, Markdown its text.
	Authors  []uuid.UUID    `json:"authors,omitempty"`
	Schema   int            `json:"schema,omitzero"`
	Markdown string         `json:"markdown,omitempty"`
	Content  jsontext.Value `json:"content,omitempty"`

	// Of a commit.
	By    uuid.UUID      `json:"by,omitzero"`
	Ref   uuid.UUID      `json:"ref,omitzero"`
	Steps jsontext.Value `json:"steps,omitempty"`

	// Of an edit, with By: whom it was for, who accepted it, whether it still
	// waits as a suggestion or a person rejected it, and what it changes.
	EditID     uuid.UUID    `json:"editId,omitzero"`
	For        uuid.UUID    `json:"for,omitzero"`
	AcceptedBy uuid.UUID    `json:"acceptedBy,omitzero"`
	Suggested  bool         `json:"suggested,omitzero"`
	Rejected   bool         `json:"rejected,omitzero"`
	Removed    bool         `json:"removed,omitzero"`
	Changes    []HeldChange `json:"changes,omitempty"`
}

// HeldChange is one change of an edit: the blocks it took away and those it
// put there, or would, as Markdown.
type HeldChange struct {
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
}

// HeldComment is where a comment, a message of the document's thread,
// stands in the text of a version.
type HeldComment struct {
	MessageID uuid.UUID `json:"messageId"`
	Version   int       `json:"version"`
	From      int       `json:"from"`
	To        int       `json:"to"`
}

// HeldFile implements module.Held.
func (Held) HeldFile() string { return "documents.jsonl" }

// HeldConversations implements module.Held.
func (h Held) HeldConversations(ctx context.Context, hold chat.Hold) ([]uuid.UUID, error) {
	return h.service.HeldConversations(ctx, hold)
}

// cursor is a line's place (module.HeldItem): its document, and which
// version, commit or edit of it the line is.
const cursor = "%s %d %d %s"

func parseCursor(s string) (documents.HeldAfter, error) {
	var out documents.HeldAfter
	if s == "" {
		return out, nil
	}
	var id, edit string
	_, err := fmt.Sscanf(s, cursor, &id, &out.Version, &out.Commit, &edit)
	if err == nil {
		out.Document, err = uuid.Parse(id)
	}
	if err == nil {
		out.Edit, err = uuid.Parse(edit)
	}
	if err != nil {
		return out, fmt.Errorf("documents: cursor %q: %w", s, err)
	}
	return out, nil
}

// HeldItems implements module.Held.
func (h Held) HeldItems(ctx context.Context, hold chat.Hold, channelID uuid.UUID, after string) iter.Seq2[module.HeldItem, error] {
	return func(yield func(module.HeldItem, error) bool) {
		from, err := parseCursor(after)
		if err != nil {
			yield(module.HeldItem{}, err)
			return
		}
		for line, err := range h.service.HeldLines(ctx, hold, channelID, from) {
			var item module.HeldItem
			if err == nil {
				item = heldItem(line)
			}
			if !yield(item, err) || err != nil {
				return
			}
		}
	}
}

func heldItem(l documents.HeldLine) module.HeldItem {
	switch {
	case l.Document != nil:
		d := l.Document
		out := HeldLine{
			Type: "document", DocumentID: d.ID, Version: d.Document.Version, At: d.UpdatedAt, MessageID: d.MessageID, Title: d.Title,
			CreatedBy: d.CreatedBy, CreatedAt: d.CreatedAt, UpdatedBy: d.UpdatedBy, Schema: d.Schema, Markdown: d.Markdown, Content: d.Tree,
		}
		for _, c := range d.Comments {
			out.Comments = append(out.Comments, HeldComment{MessageID: c.MessageID, Version: c.Version, From: c.Range.From, To: c.Range.To})
		}
		return module.HeldItem{Value: out, Cursor: fmt.Sprintf(cursor, d.ID, 0, 0, uuid.UUID{}), People: []uuid.UUID{d.CreatedBy, d.UpdatedBy}}
	case l.Version != nil:
		v := l.Version
		return module.HeldItem{Value: HeldLine{
			Type: "version", DocumentID: v.DocumentID, Version: v.Version.Version, At: v.At, Authors: v.Authors,
			Schema: v.Schema, Markdown: v.Markdown, Content: v.Tree,
		}, Cursor: fmt.Sprintf(cursor, v.DocumentID, v.Version.Version, 0, uuid.UUID{}), People: slices.Clone(v.Authors)}
	case l.Edit != nil:
		e := l.Edit
		out := HeldLine{
			Type: "edit", DocumentID: e.DocumentID, Version: e.Version, At: e.At, By: e.By,
			EditID: e.ID, For: e.For, AcceptedBy: e.AcceptedBy, Suggested: e.Suggested, Rejected: e.Rejected, Removed: e.Removed,
		}
		for _, c := range e.Changes {
			out.Changes = append(out.Changes, HeldChange{Before: c.Before, After: c.After})
		}
		return module.HeldItem{Value: out, Cursor: fmt.Sprintf(cursor, e.DocumentID, 0, 0, e.ID), People: []uuid.UUID{e.By, e.For, e.AcceptedBy}}
	default:
		c := l.Commit
		return module.HeldItem{Value: HeldLine{
			Type: "commit", DocumentID: c.DocumentID, Version: c.Version, At: c.At, By: c.By, Ref: c.Ref, Steps: c.Steps,
		}, Cursor: fmt.Sprintf(cursor, c.DocumentID, 0, c.Version, uuid.UUID{}), People: []uuid.UUID{c.By}}
	}
}
