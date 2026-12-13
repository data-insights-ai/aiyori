// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package clienterrors

import (
	"strings"
	"testing"
)

func TestTextKeepsTheCodesWordsAndDropsContent(t *testing.T) {
	const message = "fetch https://chat.example.org/api/v1/messages/4f1c2a9e-0b7d-4c1e-9a55-2d3e4f5a6b7c?q=secret#x failed"
	cases := map[string]string{
		"Cannot read properties of undefined (reading 'name')":                 "Cannot read properties of undefined (reading 'name')",
		`Unexpected token 'H', "Hello Anna, see you" is not valid JSON`:        `Unexpected token 'H', "…" is not valid JSON`,
		"no channel 4f1c2a9e-0b7d-4c1e-9a55-2d3e4f5a6b7c for anna@example.org": "no channel <id> for <email>",
		"call +4366412345678 failed":                                           "call +<n> failed",
		"it said 'see you at the station tomorrow'":                            "it said '…'",
		message: "fetch https://chat.example.org/api/v1/messages/{id} failed",
	}
	for in, want := range cases {
		got := Text(in, maxMessage)
		if got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStackKeepsFramesAndBuildFiles(t *testing.T) {
	stack := "TypeError: x is undefined\n" +
		"    at Inbox (https://chat.example.org/assets/index-B4xYz12a.js:1:23456)\n" +
		"    at render (https://chat.example.org/join#invite-secret:2:3)"
	got := Stack(stack)
	want := "TypeError: x is undefined\nat Inbox (https://chat.example.org/assets/index-B4xYz12a.js:1:23456)\nat render (https://chat.example.org/join:2:3)"
	if got != want {
		t.Errorf("Stack() = %q, want %q", got, want)
	}
	long := strings.Repeat("at f (x.js:1:1)\n", 50)
	if n := strings.Count(Stack(long), "\n") + 1; n != maxFrames {
		t.Errorf("Stack kept %d frames, want %d", n, maxFrames)
	}
}

func TestURLDropsIdentifiersQueryAndFragment(t *testing.T) {
	cases := map[string]string{
		"/channels/4f1c2a9e-0b7d-4c1e-9a55-2d3e4f5a6b7c/details?tab=files": "/channels/{id}/details",
		"https://user:pw@chat.example.org/join#mock-invite":                "https://chat.example.org/join",
		"/people/a8Kd93kdlsP":     "/people/{id}",
		"/settings/notifications": "/settings/notifications",
	}
	for in, want := range cases {
		got := URL(in)
		if got != want {
			t.Errorf("URL(%q) = %q, want %q", in, got, want)
		}
	}
}

// Firefox and Safari write a frame as function@URL:line:column; the
// address pattern leaves it whole.
func TestStackKeepsFirefoxAndSafariFrames(t *testing.T) {
	stack := "Inbox@https://chat.example.org/assets/index-B4xYz12a.js:1:23456\n" +
		"@https://chat.example.org/assets/index-B4xYz12a.js?v=3:2:3\n" +
		"render@https://chat.example.org/join#invite-secret:4:5"
	want := "Inbox@https://chat.example.org/assets/index-B4xYz12a.js:1:23456\n" +
		"@https://chat.example.org/assets/index-B4xYz12a.js:2:3\n" +
		"render@https://chat.example.org/join:4:5"
	if got := Stack(stack); got != want {
		t.Errorf("Stack() = %q, want %q", got, want)
	}
	if got := Text("from anna@example.org", maxMessage); got != "from <email>" {
		t.Errorf("an address: %q", got)
	}
}

// A path in a text loses its query, fragment and identifiers like a URL.
func TestTextScrubsRelativePaths(t *testing.T) {
	cases := map[string]string{
		"GET /api/v1/files?token=secret failed":                  "GET /api/v1/files failed",
		"opened /join#mock-invite":                               "opened /join",
		"at f (/assets/index-B4xYz12a.js?v=1:3:4)":               "at f (/assets/index-B4xYz12a.js:3:4)",
		"no /channels/4f1c2a9e-0b7d-4c1e-9a55-2d3e4f5a6b7c/pins": "no /channels/{id}/pins",
	}
	for in, want := range cases {
		if got := Text(in, maxMessage); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

// A base64 run of 16 characters or more is an identifier, with digits or
// without; the code's long names and the build's files stay.
func TestTextTreatsBase64RunsAsIdentifiers(t *testing.T) {
	const buildFile = "at useActivityItems (https://chat.example.org/assets/useActivityItems-D8f9a2b1.js:1:2)"
	cases := map[string]string{
		"token QWxhZGRpbjpvcGVuU2VzYW1l rejected":               "token <id> rejected",
		"key aGVsbG8gd29ybGQh= expired":                         "key <id> expired",
		"cursor eyJhbGciOiJIUzI1NiJ9 is stale":                  "cursor <id> is stale",
		"addEventListener failed in runWithFiberInDEV":          "addEventListener failed in runWithFiberInDEV",
		"at react_stack_bottom_frame (react-dom_client.js:1:2)": "at react_stack_bottom_frame (react-dom_client.js:1:2)",
		buildFile: buildFile,
	}
	for in, want := range cases {
		if got := Text(in, maxMessage); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestToken(t *testing.T) {
	if got := Token("abc-123_X.y"); got != "abc-123_X.y" {
		t.Errorf("Token kept %q", got)
	}
	if got := Token("not a token"); got != "" {
		t.Errorf("Token kept %q", got)
	}
}
