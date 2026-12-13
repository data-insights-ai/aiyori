// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package apidocs

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Prose makes contract text safe for VitePress, which compiles each page
// as a Vue template: outside inline code an angle bracket would open an
// element and a double brace an interpolation.
func Prose(s string) string {
	parts := strings.Split(strings.TrimSpace(s), "`")
	for i := 0; i < len(parts); i += 2 {
		parts[i] = proseEscaper.Replace(parts[i])
	}
	return strings.Join(parts, "`")
}

var proseEscaper = strings.NewReplacer("<", "&lt;", ">", "&gt;", "{", "&#123;", "}", "&#125;")

// Cell is Prose on one line of a table.
func Cell(s string) string {
	return strings.ReplaceAll(strings.Join(strings.Fields(Prose(s)), " "), "|", `\|`)
}

// contractName undoes api.GetSpec's renaming to the generated Go name.
func contractName(id string) string {
	r, size := utf8.DecodeRuneInString(id)
	return string(unicode.ToLower(r)) + id[size:]
}

// anchor is a schema's heading id on the schemas page.
func anchor(name string) string { return strings.ToLower(name) }
