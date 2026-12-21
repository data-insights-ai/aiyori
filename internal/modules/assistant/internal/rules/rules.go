// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package rules starts assistants on what happens in a channel,
// without a mention: a channel's owners and the workspace's admins set
// rules that name an assistant and an instruction for a matching message,
// a message with a file or a new member, and rules that remind the person
// concerned of an open item of the channel's record. The api matches them
// on the outbox events chat already emits and opens the assistant's
// answer through chat (WakeAssistant); the work role answers it like any
// other (docs/explanation/assistants.md, "Event rules").
package rules

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"uuid"
)

// Kind is what fires a rule.
type Kind string

// The kinds of a rule.
const (
	// KindMessage: a new message that matches the rule's words, pattern
	// and sender.
	KindMessage Kind = "message"
	// KindFile: a new message with a file, of the rule's sender if set.
	KindFile Kind = "file"
	// KindMember: a person who joins the channel.
	KindMember Kind = "member"
	// KindQuestion: an open question of the record that names whom it is
	// asked, still open AfterMinutes after it was confirmed.
	KindQuestion Kind = "question"
	// KindActionItem: an open action item AfterMinutes past its due date.
	KindActionItem Kind = "actionItem"
)

// Bounds of a rule; they keep matching cheap and a channel's rules few.
const (
	// MaxPerChannel is how many rules a channel holds.
	MaxPerChannel = 20
	maxName       = 80
	maxWords      = 20
	maxWord       = 50
	maxPattern    = 200
	// MaxInstruction bounds what a rule tells its assistant, in characters.
	MaxInstruction = 2000
)

// Rule is one event rule of a channel.
type Rule struct {
	ID          uuid.UUID
	ChannelID   uuid.UUID
	AssistantID uuid.UUID
	Name        string
	Kind        Kind
	// Words, Pattern and SenderID are what a message must hold (any of
	// Words, whole and in any case; Pattern, RE2) and who wrote it; the
	// sender also narrows a file rule. Unset ones do not count.
	Words    []string
	Pattern  string
	SenderID uuid.UUID
	// Instruction is what the assistant does on the event; empty for the
	// follow-ups, which remind without a model call.
	Instruction string
	// AfterMinutes is how long a follow-up waits; zero for the others.
	AfterMinutes int
	Paused       bool
	// CreatedBy is zero once that account was deleted.
	CreatedBy uuid.UUID
	CreatedAt time.Time
	UpdatedAt time.Time
	// Copied: the upgrade to 0.5.0 copied it into a workflow, which fires
	// it and is changed in its place (ADR 0037).
	Copied bool
	// Manageable says whether the caller may change the rule; set by
	// Service.Rules only.
	Manageable bool
}

// matches reports whether a message's text, author and files fire the
// rule: a file rule on a file, a message rule on every criterion it sets.
func (r Rule) matches(text string, author uuid.UUID, files int) bool {
	if r.SenderID != (uuid.UUID{}) && author != r.SenderID {
		return false
	}
	if r.Kind == KindFile {
		return files > 0
	}
	if len(r.Words) > 0 && !slices.ContainsFunc(r.Words, func(w string) bool { return containsWord(text, w) }) {
		return false
	}
	if r.Pattern != "" {
		re, err := regexp.Compile(r.Pattern)
		if err != nil || !re.MatchString(text) {
			return false
		}
	}
	return true
}

// containsWord reports whether text holds word as a whole word (or
// phrase) in any case: the letters and digits around it are not part of
// it, in any script.
func containsWord(text, word string) bool {
	lower := strings.ToLower(text)
	for from := 0; from <= len(lower); {
		i := strings.Index(lower[from:], word)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(word)
		before, _ := utf8.DecodeLastRuneInString(lower[:start])
		after, _ := utf8.DecodeRuneInString(lower[end:])
		if !wordRune(before) && !wordRune(after) {
			return true
		}
		_, size := utf8.DecodeRuneInString(lower[start:])
		from = start + size
	}
	return false
}

func wordRune(r rune) bool {
	return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r))
}
