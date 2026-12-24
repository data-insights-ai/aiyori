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
	_, pol, err := s.mayCreate(ctx, p, in.ChannelID, in.Run)
	if err != nil {
		return Text{}, Edited{}, err
	}
	d, there, err := s.created(ctx, p, in)
	if err != nil {
		return Text{}, Edited{}, err
	}
	var read []engine.Edit
	if !there {
		if d, read, err = s.newDocument(ctx, p, in, pol); err != nil {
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

// CheckDocument refuses what CreateDocument would, writing nothing. For a
// conversation that is not there yet (no ChannelID) it checks what holds
// in any: the title and the text.
func (s *Service) CheckDocument(ctx context.Context, in NewDocument) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if _, err := title(in.Title); err != nil {
		return err
	}
	pol, err := s.effective(ctx)
	if err != nil {
		return err
	}
	if in.ChannelID != (uuid.UUID{}) {
		if _, _, err := s.mayCreate(ctx, p, in.ChannelID, in.Run); err != nil {
			return err
		}
	}
	_, err = s.starting(ctx, p, in, pol.Limits)
	return err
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
func (s *Service) newDocument(ctx context.Context, p identity.Principal, in NewDocument, pol Policy) (Document, []engine.Edit, error) {
	name, err := title(in.Title)
	if err != nil {
		return Document{}, nil, err
	}
	if err := s.titled(ctx, p.UserID, in.ChannelID, name, in.Run); err != nil {
		return Document{}, nil, err
	}
	read, err := s.starting(ctx, p, in, pol.Limits)
	if err != nil {
		return Document{}, nil, err
	}
	in.Title = name
	d, err := s.create(ctx, p, in, engine.Empty(), pol, nil)
	return d, read, err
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

// create posts the message of a new document, in with a checked title, and
// keeps it with the text;
// then, if any, changes it in the same transaction.
func (s *Service) create(
	ctx context.Context, p identity.Principal, in NewDocument, text engine.Doc, pol Policy,
	then func(context.Context, Store, Document) (Document, error),
) (Document, error) {
	tree, err := text.JSON()
	if err != nil {
		return Document{}, fmt.Errorf("documents: write a new document: %w", err)
	}
	now := s.now()
	d := Document{
		ID: in.ID, ChannelID: in.ChannelID, Title: in.Title, CreatedBy: p.UserID, UpdatedBy: p.UserID, CreatedAt: now, UpdatedAt: now,
	}
	if d.ID == (uuid.UUID{}) {
		d.ID = uuid.NewV7()
	}
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		m, err := s.chat.Post(ctx, in.ChannelID, titleMessage(in.Title, in.Run))
		if err != nil {
			return err
		}
		d.MessageID = m.ID
		if err := tx.Insert(ctx, d, State{Schema: SchemaVersion, Tree: tree}, pol.Limits.PerConversation); err != nil {
			return err
		}
		if then != nil {
			if d, err = then(ctx, tx, d); err != nil {
				return err
			}
		}
		return tx.Emit(ctx, d.event(Created))
	})
	if err != nil {
		return Document{}, err
	}
	s.record(ctx, p, audit.DocumentCreated, chat.ChannelTarget(in.ChannelID), map[string]string{"documentId": d.ID.String()})
	return d, nil
}

// titleMessage is the message of a document: its title, which mentions nobody.
func titleMessage(title string, run Run) chat.NewMessage {
	return chat.NewMessage{Markdown: mentions.Escape(title), Automation: run.Automation}
}

// mayCreate is the conversation and the policy as it applies, once it lets p create a document
// in the conversation, in run.
func (s *Service) mayCreate(ctx context.Context, p identity.Principal, channelID uuid.UUID, run Run) (chat.ChannelView, Policy, error) {
	c, err := s.writable(ctx, channelID)
	if err != nil {
		return chat.ChannelView{}, Policy{}, err
	}
	pol, err := s.effective(ctx)
	if err != nil {
		return chat.ChannelView{}, Policy{}, err
	}
	may, err := s.creates(ctx, pol, p, c, run)
	if err != nil {
		return chat.ChannelView{}, Policy{}, err
	}
	if !may {
		return chat.ChannelView{}, Policy{}, fmt.Errorf("%w: the workspace's policy lets the conversation's owners and admins alone create documents", ErrForbidden)
	}
	return c, pol, nil
}

// creates reports whether the policy lets p create a document in c. What a
// workflow creates is its owner's to create, as a poll is
// (docs/explanation/workflows.md, "Identity"): its account manages nothing.
func (s *Service) creates(ctx context.Context, pol Policy, p identity.Principal, c chat.ChannelView, run Run) (bool, error) {
	if pol.Creators != CreatorsManagers || run.OfAdmins || manages(p, c) {
		return true, nil
	}
	if run.Owner == (uuid.UUID{}) {
		return false, nil
	}
	owner, err := s.accounts.PrincipalOf(ctx, run.Owner, uuid.UUID{})
	if err != nil {
		return false, err
	}
	seen, err := s.chat.DocumentsChannel(identity.WithPrincipal(ctx, owner), c.ID)
	if err != nil {
		return false, err
	}
	return manages(owner, seen), nil
}

// MayCreate reports whether the workspace's policy lets the caller create
// documents in a conversation they read, so whether a workflow of theirs
// may. Whether they may post there now is for the moment one is created.
func (s *Service) MayCreate(ctx context.Context, channelID uuid.UUID) (bool, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return false, err
	}
	c, err := s.chat.DocumentsChannel(ctx, channelID)
	if err != nil {
		return false, err
	}
	pol, err := s.effective(ctx)
	if err != nil {
		return false, err
	}
	return s.creates(ctx, pol, p, c, Run{})
}
