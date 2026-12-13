// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reactions_test

import (
	"os"
	"regexp"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
)

const (
	heart     = "❤"
	emojiSel  = "\ufe0f"
	textSel   = "\ufe0e"
	zwj       = "\u200d"
	keycap    = "\u20e3"
	tagFlag   = "\U0001F3F4\U000E0067\U000E0062\U000E0073\U000E0063\U000E0074\U000E007F"
	skinTone  = "\U0001F3FD"
	thumbsUp  = "\U0001F44D"
	woman     = "\U0001F469"
	laptop    = "\U0001F4BB"
	fire      = "\U0001F525"
	regionalA = "\U0001F1E6"
	regionalT = "\U0001F1F9"
)

func TestOneEmojiHasOneStoredForm(t *testing.T) {
	for in, want := range map[string]string{
		heart:                   heart + emojiSel, // bare
		heart + emojiSel:        heart + emojiSel, // emoji style
		heart + textSel:         heart + emojiSel, // text style
		thumbsUp:                thumbsUp,
		thumbsUp + skinTone:     thumbsUp + skinTone,
		woman + zwj + laptop:    woman + zwj + laptop,
		heart + zwj + fire:      heart + emojiSel + zwj + fire,
		regionalA + regionalT:   regionalA + regionalT,
		"1" + emojiSel + keycap: "1" + emojiSel + keycap,
		"1" + keycap:            "1" + emojiSel + keycap,
		tagFlag:                 tagFlag,
		// © is an emoji to Unicode: unqualified when bare, stored as ©️.
		"©": "©" + emojiSel,
	} {
		got, ok := reactions.NormalizeEmoji(in)
		if !ok || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, ok, want)
		}
	}
}

func TestAnythingButOneEmojiIsRefused(t *testing.T) {
	for _, in := range []string{
		"", "a", "1", "#", "ok", ":tada:", "<b>",
		thumbsUp + thumbsUp + thumbsUp, thumbsUp + " ", "\U0001F4AF2026",
		"⠀", "░▒", "༕",
		regionalA, skinTone, zwj, emojiSel, "1" + emojiSel,
	} {
		if got, ok := reactions.NormalizeEmoji(in); ok {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
}

// The web app's picker offers only emoji the server stores as they are.
func TestThePickersEmojiAreStoredAsTheyAre(t *testing.T) {
	src, err := os.ReadFile("../../../web/src/features/chat/emojipicker/emojis.ts")
	if err != nil {
		t.Fatal(err)
	}
	chars := regexp.MustCompile(`char: '([^']+)'`).FindAllStringSubmatch(string(src), -1)
	if len(chars) < 40 {
		t.Fatalf("found %d emoji in the picker", len(chars))
	}
	for _, m := range chars {
		if got, ok := reactions.NormalizeEmoji(m[1]); !ok || got != m[1] {
			t.Errorf("picker emoji %q: stored as %q, %v", m[1], got, ok)
		}
	}
}
