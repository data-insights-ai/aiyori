// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package reactions is chat's emoji reactions: one emoji per person and
// message, in the one form Unicode recommends, or a custom emoji the emoji
// module knows. It builds on chat's kernel (chat.Kernel).
package reactions

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Store is what reactions change in chat's database; chat's postgres
// store implements it.
type Store interface {
	// HoldStore lets a withdrawal see whether a legal hold keeps the
	// message (Kernel.CoveredNow).
	chat.HoldStore
	// MemberHolder lets a reaction check the reacting member again in its
	// transaction (chat.StillMember).
	chat.MemberHolder
	// MessageForUpdate reads a message and locks it until the end of the
	// transaction.
	MessageForUpdate(ctx context.Context, id uuid.UUID) (chat.Message, error)
	// InsertReaction stores r; false when the person had reacted so already.
	InsertReaction(ctx context.Context, r chat.Reaction) (bool, error)
	// DeleteReaction removes one person's reaction; false when there was none.
	DeleteReaction(ctx context.Context, messageID uuid.UUID, emoji string, userID uuid.UUID) (bool, error)
	// WithholdReaction removes one person's reaction from the chat and
	// keeps it for the legal holds, withdrawn at at; false when there was none.
	WithholdReaction(ctx context.Context, messageID uuid.UUID, emoji string, userID uuid.UUID, at time.Time) (bool, error)
	// Notify writes what notify is asked for into the outbox
	// (notices.ReactionsChanged).
	Notify(ctx context.Context, messages ...notify.Message) error
	// ReactionEmoji lists the different emoji on one message.
	ReactionEmoji(ctx context.Context, messageID uuid.UUID) ([]string, error)
}

// EmojiNames is the port reactions call to check that a reaction's custom
// emoji ":name:" exists; the emoji module implements it
// (docs/adr/0018-feature-modules.md, "The slots").
// Without the module there are none, and a reaction with one is refused.
type EmojiNames interface {
	Has(ctx context.Context, name string) (bool, error)
}

// noEmojiNames is EmojiNames without the module.
type noEmojiNames struct{}

func (noEmojiNames) Has(context.Context, string) (bool, error) { return false, nil }

// Service is what reactions do. Every method acts for the caller in the
// context (identity.PrincipalFrom).
type Service struct {
	k     chat.Kernel
	store Store
	// emojiNames checks custom emoji (SetEmojiNames); without the module there are none.
	emojiNames EmojiNames
}

// New builds reactions on chat's core and store.
func New(core *chat.Service, store Store) *Service {
	return &Service{k: core.Kernel(), store: store, emojiNames: noEmojiNames{}}
}

// SetEmojiNames makes the service check custom emoji with n. internal/app
// calls it from its table of core ports, before the role serves.
func (s *Service) SetEmojiNames(n EmojiNames) { s.emojiNames = n }

// Check reports a port the service needs that is unset; every role calls
// it before it serves. EmojiNames is optional and defaults to none, so
// only a nil one set by mistake fails.
func (s *Service) Check() error {
	if s.emojiNames == nil {
		return errors.New("reactions: the EmojiNames port is nil")
	}
	return nil
}

// MaxEmojiPerMessage bounds the different emoji on one message.
const MaxEmojiPerMessage = 50

var (
	emojiName  = regexp.MustCompile(`^[a-z0-9_-]{2,32}$`)
	emojiToken = regexp.MustCompile(`^:([a-z0-9_-]{2,32}):$`)
)

// CustomEmojiName reports whether a custom emoji may have the name: the
// syntax of its token ":name:" in messages and reactions, which the emoji
// module checks when one is added.
func CustomEmojiName(name string) bool { return emojiName.MatchString(name) }

// CustomEmojiToken reports whether token is a custom emoji's ":name:",
// whether or not one has that name.
func CustomEmojiToken(token string) bool {
	_, ok := customEmojiName(token)
	return ok
}

// customEmojiName returns the name in a token ":name:", if it is one.
func customEmojiName(token string) (string, bool) {
	m := emojiToken.FindStringSubmatch(token)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// normalizeEmoji accepts exactly one emoji, as its characters, and returns
// the one form it is stored in: every way to write it ("❤", "❤️", "❤︎") is
// the same reaction. A custom emoji is its token ":name:", which
// EmojiNames checks.
func normalizeEmoji(raw string) (string, error) {
	if _, ok := customEmojiName(raw); ok {
		return raw, nil
	}
	e, ok := NormalizeEmoji(raw)
	if !ok {
		return "", fmt.Errorf("%w: emoji: one emoji as its characters, or the :name: of a custom emoji", chat.ErrInvalidInput)
	}
	return e, nil
}

// knownEmoji refuses a reaction with a custom emoji that does not exist.
func (s *Service) knownEmoji(ctx context.Context, token string) error {
	name, ok := customEmojiName(token)
	if !ok {
		return nil
	}
	has, err := s.emojiNames.Has(ctx, name)
	if err != nil {
		return err
	}
	if !has {
		return fmt.Errorf("%w: emoji: no custom emoji %s", chat.ErrInvalidInput, token)
	}
	return nil
}
