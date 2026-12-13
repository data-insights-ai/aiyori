// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reactions

import (
	_ "embed"
	"encoding/json/v2"
	"strings"
	"sync"
)

// EmojiNamed returns the emoji another chat system names, as reactions
// store it: its short code (Mattermost's and Slack's "+1", "tada",
// "white_check_mark", or GitHub's) or Unicode's name in lower case with
// underscores ("thumbs_up", "red_heart", "flag_germany"). False for a name
// it does not know, a custom emoji's among them.
func EmojiNamed(name string) (string, bool) {
	e, ok := emojiNames()[strings.ToLower(strings.Trim(name, ":"))]
	return e, ok
}

// shortCodesJSON is every emoji with its short codes, Slack's and
// Mattermost's (iamcal) first, then GitHub's: rows of the emoji and its
// names, taken from emojibase-data 18.0.0 (MIT, emojidata/LICENSE-EMOJIBASE).
// The web app reads the same file for its `:name` completion.
//
//go:embed emojidata/shortcodes.json
var shortCodesJSON []byte

// emojiNames maps both kinds of names to the fully-qualified emoji.
var emojiNames = sync.OnceValue(func() map[string]string {
	out := map[string]string{}
	for line := range strings.Lines(emojiTest) {
		form, status, name, ok := parseEmojiLine(line)
		if ok && status == "fully-qualified" {
			out[unicodeName(name)] = form
		}
	}
	var rows [][]string
	if err := json.Unmarshal(shortCodesJSON, &rows); err != nil {
		panic("reactions: emojidata/shortcodes.json: " + err.Error())
	}
	for _, row := range rows {
		full, ok := NormalizeEmoji(row[0])
		if !ok {
			continue
		}
		for _, code := range row[1:] {
			out[code] = full
		}
	}
	return out
})

// unicodeName is "flag: Germany" as "flag_germany".
func unicodeName(name string) string {
	f := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return r == ' ' || r == ':' || r == ',' || r == '-' || r == '.' || r == '’' || r == '\''
	})
	return strings.Join(f, "_")
}
