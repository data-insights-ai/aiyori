// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/json/jsontext"
	"iter"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
)

// Held is the documents' part of a legal hold's export (module.Held): each
// document the hold covers as it is, with every version and commit kept.
type Held struct{ service *documents.Service }

// NewHeld builds it on service.
func NewHeld(service *documents.Service) Held { return Held{service: service} }

var _ module.Held = Held{}

// HeldLine is one line of a conversation's documents.jsonl; Type says
// whether it is a document as it is now, a version kept of it or a commit.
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

// HeldItems implements module.Held.
func (h Held) HeldItems(ctx context.Context, hold chat.Hold, channelID uuid.UUID) iter.Seq2[module.HeldItem, error] {
	return func(yield func(module.HeldItem, error) bool) {
		for line, err := range h.service.HeldLines(ctx, hold, channelID) {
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
		return module.HeldItem{Value: out, People: []uuid.UUID{d.CreatedBy, d.UpdatedBy}}
	case l.Version != nil:
		v := l.Version
		return module.HeldItem{Value: HeldLine{
			Type: "version", DocumentID: v.DocumentID, Version: v.Version.Version, At: v.At, Authors: v.Authors,
			Schema: v.Schema, Markdown: v.Markdown, Content: v.Tree,
		}, People: slices.Clone(v.Authors)}
	default:
		c := l.Commit
		return module.HeldItem{Value: HeldLine{
			Type: "commit", DocumentID: c.DocumentID, Version: c.Version, At: c.At, By: c.By, Ref: c.Ref, Steps: c.Steps,
		}, People: []uuid.UUID{c.By}}
	}
}
