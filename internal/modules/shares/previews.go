// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// noPreviews reports whether the copy of m gets no link previews: m is an
// assistant's answer, whose links could carry out what it read (docs/explanation/shared-channels.md); previews were off when m was posted or edited
// (Message.NoPreviews, which an edit never clears), so a switch turned on before a late delivery
// does not reach it; or the workspace, the channel or m's author turned
// them off since.
func (s *Service) noPreviews(ctx context.Context, sh Share, m chat.MessageView) (bool, error) {
	if m.NoPreviews || m.Answer.State != "" {
		return true, nil
	}
	w, err := s.p.Workspace.Workspace(ctx)
	if err != nil || !w.LinkPreviews {
		return true, err
	}
	c, err := s.p.Chat.Channel(ctx, sh.ChannelID)
	if err != nil || !c.LinkPreviews || s.p.Authors == nil {
		return err != nil || !c.LinkPreviews, err
	}
	on, err := s.p.Authors.LinkPreviewsOf(ctx, m.AuthorID)
	return !on, err
}
