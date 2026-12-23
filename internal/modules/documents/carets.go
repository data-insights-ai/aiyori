// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// CaretEvery is how often a person's caret in one document is told at
// most.
const CaretEvery = time.Second

// Caret is where a person is in a document: their selection's ends as
// positions in the text at Version; Left when they closed it.
type Caret struct {
	Version      int
	Anchor, Head int
	Left         bool
}

// Show tells the conversation's readers where the caller is in the
// document, as typing is told; whoever may write there is shown.
func (s *Service) Show(ctx context.Context, id uuid.UUID, c Caret) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if c.Version < 0 || c.Anchor < 0 || c.Head < 0 {
		return fmt.Errorf("%w: a caret is at a position of a version", ErrInvalidInput)
	}
	d, err := s.editable(ctx, id)
	if err != nil {
		return err
	}
	event := map[string]any{
		"type": DocumentCaret, "channelId": d.ChannelID.String(), "documentId": id.String(), "userId": p.UserID.String(), "version": c.Version,
	}
	// Leaving is told apart from moving, so the pace of one never drops the
	// other.
	key := "document-left:"
	if !c.Left {
		key = "document-caret:"
		event["anchor"], event["head"] = c.Anchor, c.Head
	}
	payload, err := json.Marshal(event, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	return s.chat.Tell(ctx, d.ChannelID, key+id.String(), CaretEvery, payload)
}
