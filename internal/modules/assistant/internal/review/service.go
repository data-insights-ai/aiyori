// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package review is a person's review of an answer held for them
// (docs/explanation/assistants.md#who-pays): its run read their own calendar,
// Drive or mail in a conversation
// others read, so the api held the answer (chat's Answer.HeldFor) and the
// work role kept its finished text here. The person reads it and posts
// exactly that text, or keeps it theirs.
package review

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// Store reads a held answer's text with the person its run's grant is
// for, and records their decision on exactly the text they saw.
type Store interface {
	AnswerPreview(ctx context.Context, replyID uuid.UUID) (Preview, error)
	DecideAnswerPreview(ctx context.Context, replyID uuid.UUID, text string, d Decision, at time.Time) (bool, error)
}

// Messages read a message as the caller may (chat): a key limited to
// other channels, or someone outside the conversation, reads nothing.
type Messages interface {
	Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error)
}

// Chat posts a held answer's text, or closes it kept (chat's answers).
type Chat interface {
	ReleaseAnswer(ctx context.Context, replyID, forID uuid.UUID, text string) error
	KeepAnswerPrivate(ctx context.Context, replyID, forID uuid.UUID) error
}

// Service is the review of held answers.
type Service struct {
	store    Store
	messages Messages
	chat     Chat
	audit    assistant.Audit
	now      func() time.Time
}

// NewService reviews held answers on store, reading them through
// messages and posting through chat.
func NewService(store Store, messages Messages, chat Chat, a assistant.Audit) *Service {
	return &Service{store: store, messages: messages, chat: chat, audit: a, now: time.Now}
}

// Preview is the caller's held answer, as far as they read its
// conversation; assistant.ErrNotFound for anyone else's, and for an
// answer that was never held.
func (s *Service) Preview(ctx context.Context, replyID uuid.UUID) (Preview, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Preview{}, err
	}
	m, err := s.messages.Message(ctx, replyID)
	if err != nil {
		return Preview{}, err
	}
	if m.Answer.HeldFor != p.UserID {
		return Preview{}, assistant.ErrNotFound
	}
	pv, err := s.store.AnswerPreview(ctx, replyID)
	if err != nil {
		return Preview{}, err
	}
	if pv.For != p.UserID {
		return Preview{}, assistant.ErrNotFound
	}
	return pv, nil
}

// Decide posts the caller's held answer (post) or keeps it, once, when
// textHash names the text they were shown (Preview.TextHash):
// the conversation gets exactly that text. assistant.ErrConflict when it
// is decided, or its text is another.
func (s *Service) Decide(ctx context.Context, replyID uuid.UUID, post bool, textHash string) (Preview, error) {
	pv, err := s.Preview(ctx, replyID)
	if err != nil {
		return Preview{}, err
	}
	if pv.Decision != "" {
		return Preview{}, fmt.Errorf("%w: the answer is decided", assistant.ErrConflict)
	}
	if textHash != pv.TextHash() {
		return Preview{}, fmt.Errorf("%w: textHash: the text is not the one shown; read it again", assistant.ErrConflict)
	}
	d := Private
	if post {
		d = Posted
		err = s.chat.ReleaseAnswer(ctx, replyID, pv.For, pv.Text)
	} else {
		err = s.chat.KeepAnswerPrivate(ctx, replyID, pv.For)
	}
	if errors.Is(err, chat.ErrAnswerClosed) {
		return Preview{}, fmt.Errorf("%w: the answer no longer waits for your review", assistant.ErrConflict)
	}
	if err != nil {
		return Preview{}, err
	}
	at := s.now()
	ok, err := s.store.DecideAnswerPreview(ctx, replyID, pv.Text, d, at)
	if err != nil {
		return Preview{}, err
	}
	if !ok {
		return Preview{}, fmt.Errorf("%w: the answer is decided", assistant.ErrConflict)
	}
	pv.Decision, pv.DecidedAt = d, at
	s.audit.Record(ctx, audit.Entry{
		Action: audit.AssistantAnswerReviewed, Target: "messages/" + replyID.String(), Actor: pv.For, Outcome: audit.OutcomeSuccess,
		Details: map[string]string{"decision": string(d), "assistant": pv.AssistantID.String(), "channel": pv.ChannelID.String()},
	})
	return pv, nil
}
