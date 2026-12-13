// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mattermost_test

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/mattermost"
)

// FuzzMattermostLine decodes arbitrary JSONL lines of an export. Its
// corpus is testdata/fuzz; go test -fuzz (make fuzz) explores further.
// No line panics Decode or what the import reads of a taken line, and a
// taken line's text fits a message and its files stay in the archive.
func FuzzMattermostLine(f *testing.F) {
	f.Fuzz(func(t *testing.T, line []byte) {
		l, err := mattermost.Decode(line)
		if err != nil {
			return
		}
		switch {
		case l.Post != nil:
			readThread(t, line, l.Post.Reply, l.Post.Replies)
		case l.DirectPost != nil:
			readThread(t, line, l.DirectPost.Reply, l.DirectPost.Replies)
		case l.User != nil:
			_, _ = l.User.DisplayName(), l.User.Keywords()
			_, _ = l.User.DarkTheme()
			_ = l.User.Language()
		case l.DirectChannel != nil:
			if n := len(l.DirectChannel.Usernames()); n < 1 || n > mattermost.MaxMembers {
				t.Fatalf("%s: %d members", line, n)
			}
		case l.Emoji != nil:
			inArchive(t, line, l.Emoji.Image)
		}
	})
}

// readThread reads a taken thread as the import does.
func readThread(t *testing.T, line []byte, root mattermost.Reply, replies []mattermost.Reply) {
	t.Helper()
	_ = mattermost.Usernames(root, replies)
	for _, r := range append([]mattermost.Reply{root}, replies...) {
		if text := r.Text(); utf8.RuneCountInString(text) > mattermost.MaxMessage || !utf8.ValidString(text) {
			t.Fatalf("%s: a text of %d characters", line, utf8.RuneCountInString(text))
		}
		for _, a := range r.Attachments {
			inArchive(t, line, a.Path)
		}
	}
}

// inArchive fails unless p names a file of the archive's data directory.
func inArchive(t *testing.T, line []byte, p string) {
	t.Helper()
	name, ok := mattermost.DataPath(p)
	if !ok || !strings.HasPrefix(name, mattermost.DataDir+"/") || slices.Contains(strings.Split(name, "/"), "..") {
		t.Fatalf("%s: the path %q leaves the archive as %q", line, p, name)
	}
}
