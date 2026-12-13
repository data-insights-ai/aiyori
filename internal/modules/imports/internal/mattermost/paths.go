// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mattermost

import (
	"path"
	"slices"
	"strings"
	"unicode/utf8"
)

// DataDir is the directory of the archive that holds the files the JSONL
// names: Mattermost's model.ExportDataDir, against which its own import
// resolves an attachment's or a custom emoji's path.
const DataDir = "data"

// CleanPath returns the clean name a path of the archive stands for, or
// false for one that leaves the archive: absolute, with "..", a
// backslash or a control character, or longer than maxText bytes.
func CleanPath(p string) (string, bool) {
	if p == "" || len(p) > maxText || !utf8.ValidString(p) || strings.ContainsFunc(p, isControl) || strings.Contains(p, `\`) {
		return "", false
	}
	if strings.HasPrefix(p, "/") || slices.Contains(strings.Split(p, "/"), "..") {
		return "", false
	}
	clean := path.Clean(p)
	if clean == "." {
		return "", false
	}
	return clean, true
}

// DataPath returns the archive name of a file the JSONL names (an
// attachment's path, a custom emoji's image), which the export writes
// relative to DataDir; false for one CleanPath refuses.
func DataPath(p string) (string, bool) {
	clean, ok := CleanPath(p)
	if !ok {
		return "", false
	}
	return DataDir + "/" + clean, true
}
