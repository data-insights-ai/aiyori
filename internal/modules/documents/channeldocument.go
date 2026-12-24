// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/engine"
)

// ChannelDocument is the one document a channel shows first, for a caller
// who reads the channel; ErrNotFound until someone opened it first, and
// while its message is gone (posted).
func (s *Service) ChannelDocument(ctx context.Context, channelID uuid.UUID) (Document, error) {
	if _, err := s.chat.DocumentsChannel(ctx, channelID); err != nil {
		return Document{}, err
	}
	d, err := s.store.ChannelDocument(ctx, channelID)
	if err != nil {
		return Document{}, err
	}
	there, err := s.posted(ctx, d)
	if err == nil && !there {
		err = ErrNotFound
	}
	return d, err
}

// posted reports whether d's message, by which people read it, is there,
// for a caller who reads the channel. Retention spares it, but that of a
// release before the documents, which ran after a rollback, did not.
func (s *Service) posted(ctx context.Context, d Document) (bool, error) {
	_, err := s.chat.DocumentChannel(ctx, d.MessageID)
	if chat.Unreadable(err) {
		return false, nil
	}
	return err == nil, err
}

// repost gives the channel's document a new message, of the caller, in
// place of one that is gone; ErrNotFound when the channel has no document.
// It removes nothing a legal hold may keep.
func (s *Service) repost(ctx context.Context, channelID uuid.UUID, run Run) (Document, error) {
	d, err := s.store.ChannelDocument(ctx, channelID)
	if err != nil {
		return Document{}, err
	}
	if _, err := s.writable(ctx, channelID); err != nil {
		return Document{}, err
	}
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.Lock(ctx, d.ID); err != nil {
			return err
		}
		// Someone may have opened it meanwhile.
		if d, err = tx.Document(ctx, d.ID); err != nil {
			return err
		}
		if there, err := s.posted(ctx, d); err != nil || there {
			return err
		}
		m, err := s.chat.Post(ctx, channelID, titleMessage(d.Title, run))
		if err != nil {
			return err
		}
		if d, err = tx.SetMessage(ctx, d.ID, m.ID); err != nil {
			return err
		}
		return tx.Emit(ctx, d.event(ChannelSet))
	})
	return d, err
}

// errOpened is a channel document another one created first.
var errOpened = errors.New("documents: the channel has its document already")

// OpenChannelDocument is the channel's document, created with the default
// layout, as the caller, when it has none yet, and under a new message of
// the caller's when its own is gone.
func (s *Service) OpenChannelDocument(ctx context.Context, channelID uuid.UUID) (Document, error) {
	return s.OpenChannelDocumentIn(ctx, channelID, Run{})
}

// OpenChannelDocumentIn is OpenChannelDocument in an automated run: a
// document it creates is marked as the run's.
func (s *Service) OpenChannelDocumentIn(ctx context.Context, channelID uuid.UUID, run Run) (Document, error) {
	d, err := s.ChannelDocument(ctx, channelID)
	if !errors.Is(err, ErrNotFound) {
		return d, err
	}
	if d, err = s.repost(ctx, channelID, run); !errors.Is(err, ErrNotFound) {
		return d, err
	}
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Document{}, err
	}
	c, pol, err := s.mayCreate(ctx, p, channelID, run)
	if err != nil {
		return Document{}, err
	}
	if err := hasOne(c); err != nil {
		return Document{}, err
	}
	name, err := title(c.Name)
	if err != nil {
		return Document{}, err
	}
	tree, err := s.layout(ctx, channelID)
	if err != nil {
		return Document{}, err
	}
	in := NewDocument{ChannelID: channelID, Title: name, Run: run}
	d, err = s.create(ctx, p, in, tree, pol, func(ctx context.Context, tx Store, d Document) (Document, error) {
		// Insert let one create at a time in here, so this is the last word.
		if _, err := tx.ChannelDocument(ctx, channelID); err == nil {
			return Document{}, errOpened
		} else if !errors.Is(err, ErrNotFound) {
			return Document{}, err
		}
		return tx.SetChannelDocument(ctx, channelID, d.ID, d.CreatedAt)
	})
	if errors.Is(err, errOpened) {
		return s.store.ChannelDocument(ctx, channelID)
	}
	return d, err
}

// SetChannelDocument makes one of the channel's documents its channel
// document, for its owners and admins; the one before stays as an ordinary
// document.
func (s *Service) SetChannelDocument(ctx context.Context, channelID, documentID uuid.UUID) (Document, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Document{}, err
	}
	c, err := s.writable(ctx, channelID)
	if err != nil {
		return Document{}, err
	}
	if err := hasOne(c); err != nil {
		return Document{}, err
	}
	if !manages(p, c) {
		return Document{}, fmt.Errorf("%w: the channel's owners and admins alone set its document", ErrForbidden)
	}
	d, err := s.store.Document(ctx, documentID)
	if err != nil {
		return Document{}, err
	}
	if d.ChannelID != channelID {
		return Document{}, ErrNotFound
	}
	if d.ChannelDocument {
		return d, nil
	}
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		var err error
		if d, err = tx.SetChannelDocument(ctx, channelID, documentID, s.now()); err != nil {
			return err
		}
		return tx.Emit(ctx, d.event(ChannelSet))
	})
	if err != nil {
		return Document{}, err
	}
	s.record(ctx, p, audit.DocumentChannelSet, chat.ChannelTarget(channelID), map[string]string{"documentId": documentID.String()})
	return d, nil
}

// hasOne refuses a direct conversation, which has no channel document.
func hasOne(c chat.ChannelView) error {
	if c.Kind == chat.KindDirect {
		return fmt.Errorf("%w: a direct conversation has no channel document", ErrConflict)
	}
	return nil
}

// words are the headings of the default layout.
type words struct{ purpose, decisions, questions, actionItems, links, recently string }

var layoutWords = map[string]words{
	"en": {"Purpose", "Decisions", "Open questions", "Action items", "Links and files", "Recently"},
	"de": {"Zweck", "Entscheidungen", "Offene Fragen", "Aufgaben", "Links und Dateien", "Zuletzt"},
	"es": {"Propósito", "Decisiones", "Preguntas abiertas", "Tareas", "Enlaces y archivos", "Recientemente"}, //nolint:misspell // Spanish
}

// Section is a part of the default layout people write themselves,
// whatever language its heading is in.
type Section string

// The sections FillSection writes in.
const (
	SectionPurpose Section = "purpose"
	SectionLinks   Section = "links"
)

// Sections are the sections FillSection knows.
func Sections() []Section { return []Section{SectionPurpose, SectionLinks} }

func (w words) heading(s Section) string {
	if s == SectionLinks {
		return w.links
	}
	return w.purpose
}

// Filled is what FillSection did: Blocks are the names of the blocks it
// wrote, none where it left the section as it was.
type Filled struct {
	Document Document
	Blocks   []string
}

// CheckSection refuses what FillSection would, writing nothing, and
// reports whether it would write: the section is there and empty, or the
// channel has no document yet.
func (s *Service) CheckSection(ctx context.Context, channelID uuid.UUID, section Section, markdown string) (bool, error) {
	c, err := s.chat.DocumentsChannel(ctx, channelID)
	if err != nil {
		return false, err
	}
	if err := hasOne(c); err != nil {
		return false, err
	}
	d, err := s.store.ChannelDocument(ctx, channelID)
	if errors.Is(err, ErrNotFound) {
		return true, s.CheckDocument(ctx, NewDocument{ChannelID: channelID, Title: string(section), Markdown: markdown})
	}
	if err != nil {
		return false, err
	}
	if _, err := s.writable(ctx, channelID); err != nil {
		return false, err
	}
	if err := s.CheckDocument(ctx, NewDocument{Title: string(section), Markdown: markdown}); err != nil {
		return false, err
	}
	at, err := s.section(ctx, d.ID, section)
	return at.Op != "", err
}

// FillSection writes markdown under a heading of the channel's document
// that has no text yet, as the caller, and opens that document if the
// channel has none (OpenChannelDocument). A section with text, or one
// nobody kept, stays as it is. What it wrote comes with an error too, for
// the caller to take back.
func (s *Service) FillSection(ctx context.Context, channelID uuid.UUID, section Section, markdown string) (Filled, error) {
	d, err := s.OpenChannelDocument(ctx, channelID)
	if err != nil {
		return Filled{}, err
	}
	at, err := s.section(ctx, d.ID, section)
	if err != nil || at.Op == "" {
		return Filled{Document: d}, err
	}
	at.Markdown = markdown
	// The block it goes into is named by its text: someone who writes there
	// meanwhile makes this ErrChanged.
	wrote, err := s.Edit(ctx, NewEdit{DocumentID: d.ID, Ref: uuid.NewV7(), Edits: []BlockEdit{at}})
	if wrote.InEffect {
		d = wrote.Document
	}
	return Filled{Document: d, Blocks: wrote.Blocks}, err
}

// section finds a section of a document by its heading in any language of
// the layout: where text goes while it is empty, no Op otherwise.
func (s *Service) section(ctx context.Context, id uuid.UUID, section Section) (BlockEdit, error) {
	_, tree, err := s.read(ctx, id)
	if err != nil {
		return BlockEdit{}, err
	}
	blocks := s.Outline(tree)
	at := slices.IndexFunc(blocks, func(b Block) bool {
		for _, w := range layoutWords {
			if level(b) > 0 && strings.EqualFold(strings.TrimSpace(strings.TrimLeft(b.Markdown, "#")), w.heading(section)) {
				return true
			}
		}
		return false
	})
	if at < 0 {
		return BlockEdit{}, nil
	}
	under := blocks[at+1:]
	if end := slices.IndexFunc(under, func(b Block) bool { return level(b) > 0 && level(b) <= level(blocks[at]) }); end >= 0 {
		under = under[:end]
	}
	empty := func(b Block) bool { return b.Type == "paragraph" && strings.TrimSpace(b.Markdown) == "" }
	switch {
	case len(under) == 0:
		return BlockEdit{Op: OpInsertAfter, Block: blocks[at].Name}, nil
	case !slices.ContainsFunc(under, func(b Block) bool { return !empty(b) }):
		return BlockEdit{Op: OpReplace, Block: under[0].Name}, nil
	}
	return BlockEdit{}, nil
}

// level is a heading's level, 0 for any other block.
func level(b Block) int {
	if b.Type != "heading" {
		return 0
	}
	return len(b.Markdown) - len(strings.TrimLeft(b.Markdown, "#"))
}

// layout is a new channel document in the workspace's language, whoever
// opens it: everyone reads it. A section whose live block no module brings
// is left out.
func (s *Service) layout(ctx context.Context, channelID uuid.UUID) (engine.Doc, error) {
	lang, err := s.language(ctx)
	if err != nil {
		return engine.Doc{}, err
	}
	w, ok := layoutWords[lang]
	if !ok {
		w = layoutWords["en"]
	}
	entries := func(kind string, open bool) map[string]any {
		params := map[string]any{"channelId": channelID.String(), "kind": kind}
		if open {
			params["open"] = true
		}
		return params
	}
	var shown []engine.Section
	for _, sec := range []engine.Section{
		{Heading: w.purpose},
		{Heading: w.decisions, Kind: "entries", Params: entries("decision", false)},
		{Heading: w.questions, Kind: "entries", Params: entries("question", true)},
		{Heading: w.actionItems, Kind: "entries", Params: entries("actionItem", true)},
		{Heading: w.links},
		{Heading: w.recently, Kind: "recent", Params: map[string]any{"channelId": channelID.String()}},
	} {
		if sec.Kind == "" || s.live.check(sec.Kind, sec.Params) == nil {
			shown = append(shown, sec)
		}
	}
	return engine.Layout(shown)
}
