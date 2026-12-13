// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sandbox_test

import (
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// A script that prints the run's key encoded, alone or inside longer
// data, leaves it as hidden from the model as one that prints it plain.
func TestTheKeyIsLeftOutInEveryCommonEncoding(t *testing.T) {
	const key = "aiy_k3y/with+odd=chars?0123456789"
	b64 := base64.StdEncoding.EncodeToString
	mime := b64([]byte("header " + key + " trailer"))
	wrapped := mime[:20] + "\r\n" + mime[20:40] + "\r\n" + mime[40:]
	upper := strings.ToUpper(hex.EncodeToString([]byte(key)))
	for name, out := range map[string]string{
		"plain":          key,
		"base64":         b64([]byte(key)),
		"url base64":     base64.RawURLEncoding.EncodeToString([]byte(key)),
		"basic auth":     "Authorization: Basic " + b64([]byte("ada:"+key)),
		"offset two":     b64([]byte("ab" + key + "cd")),
		"mime wrapped":   wrapped,
		"hex":            hex.EncodeToString([]byte(key)),
		"mixed-case hex": upper[:10] + hex.EncodeToString([]byte(key))[10:],
		"url escaped":    url.QueryEscape(key),
	} {
		got := sandbox.WithoutKey(out, []string{key})
		if !strings.Contains(got, sandbox.KeyLeftOut) {
			t.Errorf("%s left in: %s", name, got)
		}
	}
}
