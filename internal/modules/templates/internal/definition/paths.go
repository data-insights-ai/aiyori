// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"uuid"
)

// skillFile is the file a skill is read from, whatever accounts are called.
const skillFile = "SKILL.md"

// renamed is a file of a skill that got another path, or its name alone,
// as a file beside it says it.
type renamed struct{ from, to string }

// cleanPath is a path without the accounts' names, which a path writes in
// any case, addresses, the workspace's host and ids. Its extension stays:
// it reads like the end of an address.
func (d *Draft) cleanPath(name string) string {
	if name == skillFile {
		return name
	}
	ext := path.Ext(name)
	name = anEmail.ReplaceAllString(strings.TrimSuffix(name, ext), exampleEmail)
	if d.address != nil {
		name = d.address.ReplaceAllString(name, exampleHost)
	}
	return d.without(anID.ReplaceAllString(name, uuid.UUID{}.String()), true) + ext
}

// cleanPaths are the files that get another path, the longest first. Two
// that would become one are numbered.
func (d *Draft) cleanPaths(files []string) []renamed {
	taken, names := map[string]bool{}, map[string]int{}
	for _, from := range files {
		names[path.Base(from)]++
		taken[from] = d.cleanPath(from) == from
	}
	var out []renamed
	for _, from := range files {
		to := d.cleanPath(from)
		if to == from {
			continue
		}
		ext := path.Ext(to)
		stem := strings.TrimSuffix(to, ext)
		for n := 2; taken[to]; n++ {
			to = stem + "-" + strconv.Itoa(n) + ext
		}
		taken[to] = true
		out = append(out, renamed{from, to})
		// Without an extension a file's name alone may be any word.
		if base := path.Base(from); base != from && names[base] == 1 && ext != "" {
			out = append(out, renamed{base, path.Base(to)})
		}
	}
	slices.SortStableFunc(out, func(a, b renamed) int { return len(b.from) - len(a.from) })
	return out
}

// withPaths is text naming the files by their new paths.
func withPaths(text string, files []renamed) string {
	for _, f := range files {
		text = replaceWord(text, regexp.MustCompile(regexp.QuoteMeta(f.from)), f.to)
	}
	return text
}
