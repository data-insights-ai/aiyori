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
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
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

// followUp reports whether the kind reminds a person of the record
// instead of running the assistant's model.
func (k Kind) followUp() bool { return k == KindQuestion || k == KindActionItem }

func (k Kind) valid() bool {
	return k == KindMessage || k == KindFile || k == KindMember || k.followUp()
}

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
	// minAfter and maxAfter bound how long a follow-up waits, in minutes:
	// a quarter of an hour to 30 days.
	minAfter = 15
	maxAfter = 30 * 24 * 60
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

// Change is what an update changes; nil fields stay. Version is the
// rule's UpdatedAt as read.
type Change struct {
	Version      time.Time
	Name         *string
	Words        *[]string
	Pattern      *string
	Instruction  *string
	AfterMinutes *int
	Paused       *bool
}

// apply returns r with c applied.
func (c Change) apply(r Rule) Rule {
	if c.Name != nil {
		r.Name = *c.Name
	}
	if c.Words != nil {
		r.Words = *c.Words
	}
	if c.Pattern != nil {
		r.Pattern = *c.Pattern
	}
	if c.Instruction != nil {
		r.Instruction = *c.Instruction
	}
	if c.AfterMinutes != nil {
		r.AfterMinutes = *c.AfterMinutes
	}
	if c.Paused != nil {
		r.Paused = *c.Paused
	}
	return r
}

// normalized checks r and returns it with its name, instruction and words
// trimmed and its words lowercased and unique.
func (r Rule) normalized() (Rule, error) {
	r.Name, r.Instruction, r.Pattern = strings.TrimSpace(r.Name), strings.TrimSpace(r.Instruction), strings.TrimSpace(r.Pattern)
	if !r.Kind.valid() {
		return Rule{}, invalid("kind", "message, file, member, question or actionItem")
	}
	if r.Name == "" || utf8.RuneCountInString(r.Name) > maxName {
		return Rule{}, invalid("name", fmt.Sprintf("1 to %d characters", maxName))
	}
	words, err := normalWords(r.Words)
	if err != nil {
		return Rule{}, err
	}
	r.Words = words
	if err := r.checkKind(); err != nil {
		return Rule{}, err
	}
	return r, nil
}

// checkKind checks what each kind holds: a message rule matches on
// something, an instruction for the runs, a delay for the follow-ups.
func (r Rule) checkKind() error {
	if err := r.checkMatch(); err != nil {
		return err
	}
	if err := r.checkAction(); err != nil {
		return err
	}
	return r.checkPattern()
}

// checkMatch checks what a rule fires on: words and a pattern only on a
// message, a sender on a message or a file, a message rule on something.
func (r Rule) checkMatch() error {
	matches := len(r.Words) > 0 || r.Pattern != "" || r.SenderID != (uuid.UUID{})
	switch {
	case (len(r.Words) > 0 || r.Pattern != "") && r.Kind != KindMessage:
		return invalid("words and pattern", "a message rule's only")
	case r.SenderID != (uuid.UUID{}) && r.Kind != KindMessage && r.Kind != KindFile:
		return invalid("senderId", "a message or file rule's only")
	case r.Kind == KindMessage && !matches:
		return invalid("words, pattern or senderId", "a message rule needs at least one")
	}
	return nil
}

// checkAction checks what a rule does: a follow-up waits and reminds
// without an instruction, any other runs its assistant on one.
func (r Rule) checkAction() error {
	switch {
	case r.Kind.followUp() && r.Instruction != "":
		return invalid("instruction", "a follow-up reminds without one")
	case r.Kind.followUp() && (r.AfterMinutes < minAfter || r.AfterMinutes > maxAfter):
		return invalid("afterMinutes", fmt.Sprintf("%d to %d", minAfter, maxAfter))
	case !r.Kind.followUp() && r.AfterMinutes != 0:
		return invalid("afterMinutes", "a follow-up's only")
	case !r.Kind.followUp() && (r.Instruction == "" || utf8.RuneCountInString(r.Instruction) > MaxInstruction):
		return invalid("instruction", fmt.Sprintf("1 to %d characters", MaxInstruction))
	}
	return nil
}

// checkPattern checks that a pattern is a short valid RE2 expression.
func (r Rule) checkPattern() error {
	if r.Pattern == "" {
		return nil
	}
	if utf8.RuneCountInString(r.Pattern) > maxPattern {
		return invalid("pattern", fmt.Sprintf("at most %d characters", maxPattern))
	}
	if _, err := regexp.Compile(r.Pattern); err != nil {
		return invalid("pattern", "a valid RE2 pattern")
	}
	return nil
}

// normalWords trims and lowercases words and drops repeats.
func normalWords(words []string) ([]string, error) {
	if len(words) > maxWords {
		return nil, invalid("words", fmt.Sprintf("at most %d", maxWords))
	}
	out := make([]string, 0, len(words))
	for _, w := range words {
		w = strings.ToLower(strings.TrimSpace(w))
		if w == "" || utf8.RuneCountInString(w) > maxWord {
			return nil, invalid("words", fmt.Sprintf("each 1 to %d characters", maxWord))
		}
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out, nil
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

func invalid(field, want string) error {
	return fmt.Errorf("%w: %s: %s", assistant.ErrInvalidInput, field, want)
}
