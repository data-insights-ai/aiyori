// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reactions

import (
	_ "embed"
	"fmt"
	"strings"
	"sync"
)

// emojiTest is Unicode's emoji-test.txt, version 17.0, unchanged; its
// license, the Unicode License v3, is emojidata/LICENSE-UNICODE.
//
//go:embed emojidata/emoji-test.txt
var emojiTest string

const textSelector = "\ufe0e"

// NormalizeEmoji returns the fully-qualified form of s when s is one emoji
// sequence that Unicode recommends for general interchange (RGI), in any
// of its qualified, minimally qualified or unqualified forms, so "❤",
// "❤️" and "❤︎" are one emoji. The text-style selector U+FE0E is dropped
// first. Anything else, two emoji, text, a lone skin tone or a lone
// regional indicator, is false.
func NormalizeEmoji(s string) (string, bool) {
	full, ok := emojiForms()[strings.ReplaceAll(s, textSelector, "")]
	return full, ok
}

// emojiForms maps every form of every RGI emoji to its fully-qualified form.
var emojiForms = sync.OnceValue(func() map[string]string {
	out := map[string]string{}
	full := map[string]string{} // name → fully-qualified form
	for line := range strings.Lines(emojiTest) {
		form, status, name, ok := parseEmojiLine(line)
		if !ok {
			continue
		}
		switch status {
		case "fully-qualified":
			full[name] = form
			out[form] = form
		case "minimally-qualified", "unqualified":
			// Each follows its fully-qualified form in the file.
			if f, ok := full[name]; ok {
				out[form] = f
			}
		}
	}
	return out
})

// parseEmojiLine reads "1F44D ; fully-qualified # 👍 E0.6 thumbs up" into the
// sequence, its status and its name; components and comments are not ok.
func parseEmojiLine(line string) (form, status, name string, ok bool) {
	data, comment, found := strings.Cut(line, "#")
	points, status, hasStatus := strings.Cut(data, ";")
	if !found || !hasStatus {
		return "", "", "", false
	}
	var b strings.Builder
	for p := range strings.FieldsSeq(points) {
		var r rune
		if _, err := fmt.Sscanf(p, "%x", &r); err != nil {
			return "", "", "", false
		}
		b.WriteRune(r)
	}
	// The comment is "<emoji> E<version> <name>".
	fields := strings.SplitN(strings.TrimSpace(comment), " ", 3)
	if len(fields) < 3 {
		return "", "", "", false
	}
	return b.String(), strings.TrimSpace(status), strings.TrimSpace(fields[2]), true
}
