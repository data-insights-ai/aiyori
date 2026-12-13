// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant

import (
	"cmp"
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// CommandAnswer is a slash command's answer while it streams and until
// its caller dismisses it or it expires (docs/explanation/security.md):
// only the caller reads it, and it is never a message.
type CommandAnswer struct {
	// ID is the run's id.
	ID          uuid.UUID
	AssistantID uuid.UUID
	// OwnerID is the person who ran the command, the only reader.
	OwnerID uuid.UUID
	// State is writing, then done or failed.
	State chat.AnswerState
	// Problem is why it failed, cutOff on a done one at its limit.
	Problem  chat.AnswerProblem
	Markdown string
	// Request is what the caller asked, for the work role, which answers
	// it; the job names only the run, so the question stays here.
	Request CommandRequest
}

// CommandRequest is a command as its caller ran it; a translation is one
// too (translate.go), with its language as Arguments and either the
// thread's first message or MessageID, the one message, and so is a draft
// revision (Draft).
type CommandRequest struct {
	Name         string
	Arguments    string
	ThreadRootID uuid.UUID
	MessageID    uuid.UUID
	// KeyID is the API key the caller ran it with, zero for a browser
	// session: the run does no more than that key may, and nothing once
	// it is revoked (ADR 0009).
	KeyID uuid.UUID
	// At is when it ran, which /summarize and /ask count back from.
	At time.Time
	// Draft is a draft revision's ask (DraftCommand), zero for any other.
	Draft DraftAsk
}

// CommandAnswers keeps the answers of slash commands for a short time;
// internal/modules/assistant/internal/redis implements it. Answer finds nothing
// (ErrNotFound) for one that expired or was dismissed.
type CommandAnswers interface {
	// PutAnswer stores a new answer and keeps it for the store's time.
	PutAnswer(ctx context.Context, a CommandAnswer) error
	// UpdateAnswer replaces an answer that is still kept and keeps it for
	// the store's time from now on; kept is false for one that is gone,
	// which stays gone.
	UpdateAnswer(ctx context.Context, a CommandAnswer) (kept bool, err error)
	Answer(ctx context.Context, id uuid.UUID) (CommandAnswer, error)
	DeleteAnswer(ctx context.Context, id uuid.UUID) error
}

// WithCommandAnswers lets the service read and dismiss the callers'
// command answers in answers.
func WithCommandAnswers(answers CommandAnswers) Option {
	return func(s *Service) { s.answers = answers }
}

// CommandAnswer returns one of the caller's command answers; any other
// person's, one that expired and one never stored are ErrNotFound alike.
func (s *Service) CommandAnswer(ctx context.Context, id uuid.UUID) (CommandAnswer, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return CommandAnswer{}, err
	}
	if s.answers == nil {
		return CommandAnswer{}, ErrNotFound
	}
	a, err := s.answers.Answer(ctx, id)
	if err != nil {
		return CommandAnswer{}, err
	}
	if a.OwnerID != p.UserID {
		return CommandAnswer{}, ErrNotFound
	}
	return a, nil
}

// DismissCommandAnswer deletes one of the caller's command answers at
// once: the caller has read it. One that is gone already is no error.
func (s *Service) DismissCommandAnswer(ctx context.Context, id uuid.UUID) error {
	_, err := s.CommandAnswer(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.answers.DeleteAnswer(ctx, id)
}

// TranslateCommand names a translation among the commands' requests: it
// is in no menu, but runs as a personal command does (translateMessage):
// private, paid by the personal side, kept as a command answer and never
// stored with the message.
const TranslateCommand = "translate"

// TranslationRequest asks for a message, or its whole thread, in a
// language.
type TranslationRequest struct {
	MessageID uuid.UUID
	// Thread translates the message's thread: its first message and its
	// replies.
	Thread bool
	// Language is the BCP 47 tag to translate into.
	Language string
}

// Translation is a started translation: the assistant that translates
// and the answer that streams, or the problem why there is none.
type Translation struct {
	AssistantID uuid.UUID
	AnswerID    uuid.UUID
	Problem     string
}

// MachineTranslation is what a command answer that is a translation
// translates, so clients mark it as machine translated.
type MachineTranslation struct {
	// MessageID is the message, or the thread's first message.
	MessageID uuid.UUID
	Thread    bool
	Language  string
}

// Translation says whether the answer is a machine translation, and of
// what.
func (a CommandAnswer) Translation() (MachineTranslation, bool) {
	r := a.Request
	if r.Name != TranslateCommand {
		return MachineTranslation{}, false
	}
	return MachineTranslation{
		MessageID: cmp.Or(r.MessageID, r.ThreadRootID), Thread: r.ThreadRootID != (uuid.UUID{}), Language: r.Arguments,
	}, true
}

// Translator starts translations; Commands does, in serve.
type Translator interface {
	Translate(ctx context.Context, req TranslationRequest) (Translation, error)
}

// WithTranslator lets the service start translations through t.
func WithTranslator(t Translator) Option {
	return func(s *Service) { s.translator = t }
}

// Translate starts a translation for the caller (Commands.Translate);
// ErrNotFound when the service has no translator.
func (s *Service) Translate(ctx context.Context, req TranslationRequest) (Translation, error) {
	if s.translator == nil {
		return Translation{}, ErrNotFound
	}
	return s.translator.Translate(ctx, req)
}
