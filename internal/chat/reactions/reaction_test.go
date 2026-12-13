// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reactions_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
)

// emojiNames knows the custom emoji it lists.
type emojiNames []string

func (n emojiNames) Has(_ context.Context, name string) (bool, error) {
	return slices.Contains(n, name), nil
}

// A reaction with a custom emoji needs one its EmojiNames port knows;
// taking a reaction back does not, so an emoji deleted since can be.
func TestAReactionsCustomEmojiIsCheckedThroughThePort(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	m := h.Post(ada, c.ID, "Ready :shipit:")
	if err := h.service.React(ada, m.ID, ":shipit:"); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("without the module: %v, want ErrInvalidInput", err)
	}
	h.service.SetEmojiNames(emojiNames{"shipit"})
	if err := h.service.React(ada, m.ID, ":shipit:"); err != nil {
		t.Fatal(err)
	}
	if err := h.service.React(ada, m.ID, ":nope:"); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("an unknown custom emoji: %v, want ErrInvalidInput", err)
	}
	h.service.SetEmojiNames(emojiNames{})
	if err := h.service.Unreact(ada, m.ID, ":shipit:"); err != nil {
		t.Errorf("take back a deleted emoji: %v", err)
	}
}

// The no-op default passes the check; a nil port set by mistake fails it.
func TestChatChecksItsEmojiNamesPort(t *testing.T) {
	h := newHarness(t)
	h.service.SetEmojiNames(nil)
	if err := h.service.Service.Check(); err == nil {
		t.Error("a nil port passed the check")
	}
}

func TestOnlyTheTokensSyntaxNamesACustomEmoji(t *testing.T) {
	for name, want := range map[string]bool{"shipit": true, "party-parrot_2": true, "x": false, "Ship It": false, ":shipit:": false} {
		if got := reactions.CustomEmojiName(name); got != want {
			t.Errorf("%q: %v, want %v", name, got, want)
		}
	}
}
