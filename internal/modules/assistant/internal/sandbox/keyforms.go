// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sandbox

import (
	"encoding/base64"
	"encoding/hex"
	"regexp"
	"strings"
)

// minKeyForm is the shortest encoded piece keyForms looks for: a shorter
// one would match unrelated output.
const minKeyForm = 8

// keyForms match secret encoded as a script may print it: hex in any
// case, and base64 (standard or URL alphabet) of the secret alone or
// inside longer data, such as Basic auth's user:key, at each of the three
// byte offsets, also wrapped across lines as MIME wraps it. Inside longer
// data only the characters that come from the secret's bytes alone are
// matched: those beside them depend on the data around it.
func keyForms(secret []byte) []*regexp.Regexp {
	out := []*regexp.Regexp{regexp.MustCompile("(?i)" + hex.EncodeToString(secret))}
	for _, enc := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
		for offset := range 3 {
			full := enc.EncodeToString(append(make([]byte, offset), secret...))
			start, end := (8*offset+5)/6, 8*(offset+len(secret))/6
			if end-start < minKeyForm {
				continue
			}
			chars := strings.Split(full[start:end], "")
			for i, c := range chars {
				chars[i] = regexp.QuoteMeta(c)
			}
			out = append(out, regexp.MustCompile(strings.Join(chars, `(?:\r?\n)?`)))
		}
	}
	return out
}
