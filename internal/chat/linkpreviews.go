// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"errors"
	"fmt"
	"uuid"
)

// LinkSource is what chat says of where a message's links come from, for
// their previews: who posted it, whether it is an assistant's answer, and
// whether its channel lets new links get previews.
type LinkSource struct {
	AuthorID uuid.UUID
	// Answer: an answer's text can carry what the assistant read (a mail,
	// a file), which a link fetched by the server would carry out.
	Answer bool
	// ChannelPreviews is the channel's Channel.LinkPreviews.
	ChannelPreviews bool
	// NoPreviews is the message's Message.NoPreviews: a switch was off
	// when it was posted or edited, or, for a relayed copy, at its origin.
	NoPreviews bool
}

// LinkSource returns where a message's links come from; it checks no
// caller. A message that is gone, or whose channel is, has the zero
// LinkSource: no previews. The previews module asks it.
func (s *Service) LinkSource(ctx context.Context, messageID uuid.UUID) (LinkSource, error) {
	m, err := s.store.MessageByID(ctx, messageID)
	if errors.Is(err, ErrNotFound) {
		return LinkSource{}, nil
	}
	if err != nil {
		return LinkSource{}, err
	}
	c, err := s.store.ChannelByID(ctx, m.ChannelID)
	if errors.Is(err, ErrNotFound) {
		return LinkSource{}, nil
	}
	return LinkSource{
		AuthorID: m.AuthorID, Answer: m.Answer.State != "", ChannelPreviews: c.LinkPreviews, NoPreviews: m.NoPreviews,
	}, err
}

// Authors reads whether a person lets the links they post get previews
// (identity's people part answers it, WithAuthors); without it everyone
// does.
type Authors interface {
	LinkPreviewsOf(ctx context.Context, userID uuid.UUID) (bool, error)
}

// WithAuthors makes the service read whose links get no previews from a.
func WithAuthors(a Authors) Option { return func(s *Service) { s.authors = a } }

// PreviewsOff reports whether the links an author posts in c now get no
// previews (Message.NoPreviews): the workspace, the channel or the
// author turned them off. Recorded with a post or an edit, so a switch
// turned on later does not reach what was posted before (the shares
// module sends it to the other side of a shared channel).
func (s *Service) PreviewsOff(ctx context.Context, c Channel, authorID uuid.UUID) (bool, error) {
	if !c.LinkPreviews {
		return true, nil
	}
	w, err := s.rules(ctx)
	if err != nil || !w.LinkPreviews || s.authors == nil {
		return !w.LinkPreviews, err
	}
	on, err := s.authors.LinkPreviewsOf(ctx, authorID)
	if err != nil {
		return true, fmt.Errorf("read the author's preferences: %w", err)
	}
	return !on, nil
}
