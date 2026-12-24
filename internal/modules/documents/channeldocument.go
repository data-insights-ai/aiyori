// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/engine"
)

// ChannelDocument is the one document a channel shows first, for a caller
// who reads the channel; ErrNotFound until someone opened it first.
func (s *Service) ChannelDocument(ctx context.Context, channelID uuid.UUID) (Document, error) {
	if _, err := s.chat.DocumentsChannel(ctx, channelID); err != nil {
		return Document{}, err
	}
	return s.store.ChannelDocument(ctx, channelID)
}

// errOpened is a channel document another one created first.
var errOpened = errors.New("documents: the channel has its document already")

// OpenChannelDocument is the channel's document, created with the default
// layout, as the caller, when it has none yet.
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
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Document{}, err
	}
	c, pol, err := s.mayCreate(ctx, p, channelID)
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
