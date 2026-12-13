// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// A message's text is its versions' (chat.message_versions); in an end-to-end
// encrypted channel that is the MLS ciphertext, never text
// (docs/adr/0006-end-to-end-encryption.md). Every reader below was checked
// to show it only as ciphertext or to refuse the channel; a new one is
// checked the same way and added here, or reads through chat's Bodies.

// versionReaders are the files that call the chat store's version reads,
// each with how it keeps an encrypted channel's ciphertext from being read
// as text.
var versionReaders = map[string]string{
	"internal/chat/reads.go":              "bodies puts it into Ciphertext; Bodies refuses the channel",
	"internal/chat/records/held.go":       "a legal hold keeps the ciphertext, marked Encrypted",
	"internal/chat/messages/messages.go":  "newVersion: the edit's own text, ciphertext in an encrypted channel",
	"internal/chat/answers/writing.go":    "an answer is written only where chat.Writable allows: no encrypted channel",
	"internal/chat/answers/asking.go":     "only a plain post asks an assistant",
	"internal/chat/mentions/mentions.go":  "BroadcastHad: only a plain edit is parsed for mentions",
	"internal/chat/history/lists.go":      "refuses an encrypted channel",
	"internal/chat/importing/messages.go": "imports write only channels they create, never encrypted ones",
}

// versionQueries are the SQL query files that read chat.message_versions.
var versionQueries = map[string]string{
	"internal/chat/postgres/queries/messages.sql":   "the store's version reads, called only by versionReaders",
	"internal/chat/postgres/queries/holds.sql":      "a legal hold keeps the ciphertext",
	"internal/chat/postgres/queries/embeddings.sql": "only of channels that are not encrypted",
	"internal/chat/postgres/queries/retention.sql":  "deletes versions, reads none",
}

// versionReads are the chat store's methods that return message text.
var versionReads = map[string]bool{"LatestVersions": true, "VersionsOfMessage": true, "VersionsOfMessages": true}

// versionStores implement the store: the adapter and the fakes.
var versionStores = []string{"internal/chat/postgres/", "internal/chat/chattest/", "internal/module/moduletest/"}

func TestMessageTextIsReadOnlyWhereEncryptionIsHandled(t *testing.T) {
	t.Parallel()
	root := openRoot(t)
	for _, f := range sourceFiles(t, root, ".go") {
		if f.Generated || strings.HasSuffix(f.Path, "_test.go") || versionReaders[f.Path] != "" || hasAnyPrefix(f.Path, versionStores) {
			continue
		}
		src, err := root.ReadFile(f.Path)
		if err != nil {
			t.Fatal(err)
		}
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, f.Path, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && versionReads[sel.Sel.Name] {
					t.Errorf("%s: %s reads message text, which is ciphertext in an end-to-end encrypted channel: "+
						"read through chat's Bodies, or handle the channel and add the file to versionReaders", fset.Position(call.Pos()), sel.Sel.Name)
				}
			}
			return true
		})
	}
}

func TestMessageTextQueriesHandleEncryption(t *testing.T) {
	t.Parallel()
	root := openRoot(t)
	for _, f := range sourceFiles(t, root, ".sql") {
		if strings.Contains(f.Path, "/migrations/") || versionQueries[f.Path] != "" {
			continue
		}
		src, err := root.ReadFile(f.Path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(src), "message_versions") {
			t.Errorf("%s: reads chat.message_versions, which holds ciphertext in an end-to-end encrypted channel: "+
				"handle the channel and add the file to versionQueries", f.Path)
		}
	}
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}
