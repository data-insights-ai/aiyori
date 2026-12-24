// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/engine"
)

// NewDocument is a document to create: with Markdown its text is written as
// one edit, by the rules of Edit. ID, when set, is the document's: the same
// one created again is the one that is there.
type NewDocument struct {
	ID        uuid.UUID
	ChannelID uuid.UUID
	Title     string
	Markdown  string
	Run       Run
}

// text is the edit that writes in's Markdown.
func (in NewDocument) text() []BlockEdit { return []BlockEdit{{Op: OpAppend, Markdown: in.Markdown}} }

// Create creates an empty document (CreateDocument).
func (s *Service) Create(ctx context.Context, channelID uuid.UUID, title string) (Text, error) {
	t, _, err := s.CreateDocument(ctx, NewDocument{ChannelID: channelID, Title: title})
	return t, err
}

// CreateDocument posts a new document's message as the caller and keeps
// the document with it, both or neither; then it writes its text, which
// is what became of it: in a conversation where automation only proposes,
// a suggestion in an empty document.
func (s *Service) CreateDocument(ctx context.Context, in NewDocument) (Text, Edited, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Text{}, Edited{}, err
	}
	pol, err := s.mayCreate(ctx, p, in.ChannelID)
	if err != nil {
		return Text{}, Edited{}, err
	}
	d, there, err := s.created(ctx, p, in)
	if err != nil {
		return Text{}, Edited{}, err
	}
	var read []engine.Edit
	if !there {
		if d, read, err = s.newDocument(ctx, p, in, pol.Limits); err != nil {
			return Text{}, Edited{}, err
		}
	}
	wrote := Edited{Document: d, InEffect: true}
	if in.Markdown != "" {
		// Its id is the document's: one of each is enough to know it again.
		if wrote, err = s.edit(ctx, NewEdit{DocumentID: d.ID, Ref: d.ID, Run: in.Run, Edits: in.text()}, read); err != nil {
			return Text{}, Edited{}, err
		}
	}
	t, err := s.Get(ctx, d.ID)
	return t, wrote, err
}

// created is the document of in's id, if p created it before.
func (s *Service) created(ctx context.Context, p identity.Principal, in NewDocument) (Document, bool, error) {
	if in.ID == (uuid.UUID{}) {
		return Document{}, false, nil
	}
	d, err := s.store.Document(ctx, in.ID)
	switch {
	case errors.Is(err, ErrNotFound):
		return Document{}, false, nil
	case err != nil:
		return Document{}, false, err
	case d.CreatedBy != p.UserID || d.ChannelID != in.ChannelID:
		return Document{}, false, fmt.Errorf("%w: the id is another document's", ErrConflict)
	}
	return d, true, nil
}

// newDocument creates in, empty, once its text would fit, and answers that
// text as read, nil for none.
func (s *Service) newDocument(ctx context.Context, p identity.Principal, in NewDocument, l Limits) (Document, []engine.Edit, error) {
	name, err := title(in.Title)
	if err != nil {
		return Document{}, nil, err
	}
	if err := s.titled(ctx, p.UserID, in.ChannelID, name, in.Run.Material); err != nil {
		return Document{}, nil, err
	}
	read, err := s.starting(ctx, p, in, l)
	if err != nil {
		return Document{}, nil, err
	}
	tree, err := engine.Empty().JSON()
	if err != nil {
		return Document{}, nil, fmt.Errorf("documents: write the empty document: %w", err)
	}
	now := s.now()
	d := Document{
		ID: in.ID, ChannelID: in.ChannelID, Title: name, CreatedBy: p.UserID, UpdatedBy: p.UserID, CreatedAt: now, UpdatedAt: now,
	}
	if d.ID == (uuid.UUID{}) {
		d.ID = uuid.NewV7()
	}
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		// A title is no message of its own: it mentions nobody.
		m, err := s.chat.Post(ctx, in.ChannelID, chat.NewMessage{Markdown: mentions.Escape(name)})
		if err != nil {
			return err
		}
		d.MessageID = m.ID
		if err := tx.Insert(ctx, d, State{Schema: SchemaVersion, Tree: tree}, l.PerConversation); err != nil {
			return err
		}
		return tx.Emit(ctx, d.event(Created))
	})
	if err != nil {
		return Document{}, nil, err
	}
	s.record(ctx, p, audit.DocumentCreated, chat.ChannelTarget(in.ChannelID), map[string]string{"documentId": d.ID.String()})
	return d, read, nil
}

// starting reads the text of a new document and refuses one it could not
// hold, before there is an empty one of it. A held answer publishes no
// title either.
func (s *Service) starting(ctx context.Context, p identity.Principal, in NewDocument, l Limits) ([]engine.Edit, error) {
	if err := s.notHeld(ctx, p.UserID, in.Run.ID); err != nil || in.Markdown == "" {
		return nil, err
	}
	edits, err := s.written(ctx, p.UserID, in.text(), l)
	if err != nil {
		return nil, err
	}
	swaps, err := engine.Empty().Plan(edits)
	if err != nil {
		return nil, planError(err)
	}
	_, err = s.fits(ctx, p.UserID, engine.Empty(), swaps, l)
	return edits, err
}

// mayCreate is the policy as it applies, once it lets p create a document
// in the conversation.
func (s *Service) mayCreate(ctx context.Context, p identity.Principal, channelID uuid.UUID) (Policy, error) {
	c, err := s.writable(ctx, channelID)
	if err != nil {
		return Policy{}, err
	}
	pol, err := s.effective(ctx)
	if err != nil {
		return Policy{}, err
	}
	if pol.Creators == CreatorsManagers && !manages(p, c) {
		return Policy{}, fmt.Errorf("%w: the workspace's policy lets the conversation's owners and admins alone create documents", ErrForbidden)
	}
	return pol, nil
}
