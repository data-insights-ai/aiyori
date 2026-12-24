// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/engine"
)

// originDocument is the document's own text among a run's material: what it
// shows already an edit does not bring in.
const originDocument foreign.OriginKind = "document"

// automation reports whether an account is no person: an assistant, a
// workflow or another service account.
func (s *Service) automation(ctx context.Context, account uuid.UUID) (bool, error) {
	kinds, err := s.accounts.Kinds(ctx, []uuid.UUID{account})
	return kinds[account] != identity.KindPerson, err
}

// byHand refuses automation what has neither a mark nor a suggestion: it
// edits by blocks (Edit).
func (s *Service) byHand(ctx context.Context, account uuid.UUID) error {
	automation, err := s.automation(ctx, account)
	if err == nil && automation {
		return fmt.Errorf("%w: a person does this; an assistant, a workflow or another service account uses editDocumentBlocks", ErrForbidden)
	}
	return err
}

// judged settles whether automation's edit w of d is in effect.
func (s *Service) judged(ctx context.Context, d Document, w *writing) error {
	run := w.in.Run
	if err := s.notHeld(ctx, w.by, run.ID); err != nil {
		return err
	}
	autonomy, err := s.chat.Autonomy(ctx, d.ChannelID)
	if err != nil {
		return err
	}
	_, tree, err := s.read(ctx, d.ID)
	if err != nil {
		return err
	}
	w.foreign, err = s.foreignIn(ctx, d.ChannelID, added(w.edits), engine.Says(tree), run.Material)
	if err != nil {
		return err
	}
	w.inEffect = autonomy == identity.AutonomyAct && !run.Propose && len(w.foreign) == 0 && s.judge().MayPost(ctx, run.For, d.ChannelID)
	return nil
}

func (s *Service) judge() foreign.Judge { return foreign.Judge{Chat: s.chat, Accounts: s.accounts} }

// added is what an edit writes, as the document will hold it.
func added(edits []engine.Edit) string {
	docs := make([]engine.Doc, len(edits))
	for i, e := range edits {
		docs[i] = e.New
	}
	return engine.Says(docs...)
}

// foreignIn are the URLs and mentions of text that neither the document
// has already nor a person who may post in the conversation wrote.
func (s *Service) foreignIn(ctx context.Context, channelID uuid.UUID, text, has string, material []foreign.Material) ([]foreign.Found, error) {
	known := foreign.Material{Origin: foreign.Origin{Kind: originDocument}, Text: has}
	posters := s.judge().Posters(ctx, channelID)
	trusted := func(m foreign.Material) bool { return m.Origin.Kind == originDocument || posters(m) }
	find := func(material []foreign.Material) []foreign.Found {
		return foreign.Find(text, uuid.UUID{}, append(material, known), trusted)
	}
	// The material is read only for an edit that has something to compare.
	if len(find(nil)) == 0 {
		return nil, nil
	}
	resolved, err := s.judge().Resolved(ctx, channelID, material)
	if err != nil {
		return nil, err
	}
	return find(resolved), nil
}

// notHeld refuses an edit of an assistant's run whose answer is held for
// the person who asked (chat's Answer.HeldFor): it read their own data, and
// the conversation reads the document.
func (s *Service) notHeld(ctx context.Context, by, runID uuid.UUID) error {
	kinds, err := s.accounts.Kinds(ctx, []uuid.UUID{by})
	if err != nil || kinds[by] != identity.KindAssistant || runID == (uuid.UUID{}) {
		return err
	}
	answers, _, err := s.chat.MessagesByID(ctx, []uuid.UUID{runID})
	if err != nil {
		return err
	}
	if len(answers) != 1 || answers[0].Answer.HeldFor != (uuid.UUID{}) {
		return fmt.Errorf("%w: the answer is held for the person who asked, who sees it first; write nothing of it into a document", chat.ErrConflict)
	}
	return nil
}

// titled refuses automation a title that brings in a URL or a mention: a
// title is in effect at once, with nothing to suggest it by.
func (s *Service) titled(ctx context.Context, account, channelID uuid.UUID, title string, material []foreign.Material) error {
	automation, err := s.automation(ctx, account)
	if err != nil || !automation {
		return err
	}
	found, err := s.foreignIn(ctx, channelID, title, "", material)
	if err == nil && len(found) > 0 {
		return fmt.Errorf("%w: title: no URL or mention that no person of the conversation wrote", ErrInvalidInput)
	}
	return err
}

// renames refuses automation another title where it only proposes.
func (s *Service) renames(ctx context.Context, account, channelID uuid.UUID, title string) error {
	automation, err := s.automation(ctx, account)
	if err != nil || !automation {
		return err
	}
	autonomy, err := s.chat.Autonomy(ctx, channelID)
	if err != nil {
		return err
	}
	if autonomy != identity.AutonomyAct {
		return fmt.Errorf("%w: a person renames a document in a conversation where automation only proposes", ErrForbidden)
	}
	return s.titled(ctx, account, channelID, title, nil)
}
