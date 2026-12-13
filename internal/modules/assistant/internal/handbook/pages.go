// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package handbook

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/data-insights-ai/aiyori/internal/chat/search"
)

// section is a part of a page: its introduction before the first "## "
// heading, or a "## " or "### " heading with what follows up to the next.
type section struct {
	// admin says the page is one of how-to/administer.
	admin   bool
	page    string
	heading string
	// parent is the "## " heading a "### " section is under.
	parent string
	link   string
	text   string
	// words are the folded words of the page's title, the heading and the
	// text, the title's and heading's twice: a word there says more.
	words []string
}

// docsBase is where the web image serves the website (deploy/web/Caddyfile).
const docsBase = "/docs/"

// load reads every Markdown page of pages into its sections. A page's
// path is its path on the website.
func load(pages fs.FS) ([]section, error) {
	var out []section
	err := fs.WalkDir(pages, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(name) != ".md" {
			return err
		}
		b, err := fs.ReadFile(pages, name)
		if err != nil {
			return err
		}
		out = append(out, sections(name, string(b))...)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("handbook: %w", err)
	}
	return out, nil
}

// sections splits the page at name into its sections, skipping headings
// inside code blocks.
func sections(name, markdown string) []section {
	page := pageLink(strings.TrimSuffix(name, ".md"))
	base := section{admin: strings.HasPrefix(name, "how-to/administer/"), link: page}
	var out []section
	current, body := base, []string{}
	flush := func() {
		current.text = strings.TrimSpace(linked(path.Dir(name), page, strings.Join(body, "\n")))
		if current.text != "" || current.heading != "" {
			out = append(out, current)
		}
	}
	fenced, under := false, ""
	for line := range strings.SplitSeq(markdown, "\n") {
		switch {
		case strings.HasPrefix(line, "```"):
			fenced = !fenced
		case fenced:
		case strings.HasPrefix(line, "# ") && base.page == "":
			base.page = strings.TrimSpace(line[2:])
			current.page = base.page
			continue
		case strings.HasPrefix(line, "## "), strings.HasPrefix(line, "### "):
			flush()
			level, text, _ := strings.Cut(line, " ")
			current, body = base, nil
			current.heading = strings.TrimSpace(text)
			if level == "##" {
				under = current.heading
			} else {
				current.parent = under
			}
			current.link = page + "#" + anchor(current.heading)
			continue
		}
		body = append(body, line)
	}
	flush()
	for i, s := range out {
		out[i].words = slices.Concat(search.Words(s.title()), search.Words(s.title()), search.Words(plain(s.text)))
	}
	return out
}

// title is what names the section: its page and headings.
func (s section) title() string { return strings.Join([]string{s.page, s.parent, s.heading}, " ") }

// pageLink is the website's path of the page whose file, without ".md",
// is name, as VitePress serves it with clean URLs.
func pageLink(name string) string {
	name = strings.TrimSuffix(strings.TrimSuffix(name, "README"), "index")
	return docsBase + name
}

// mdLink is a Markdown link or image; linkTarget a target without a scheme.
var (
	mdLink     = regexp.MustCompile(`(!?)\[([^\]]*)\]\(([^)\s]*)\)`)
	withScheme = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
)

// linked turns the relative links of a page's text in dir into paths on
// the website, so a link read there works in the chat too; a link out of
// the website (to the repository) keeps only its text.
func linked(dir, page, text string) string {
	return mdLink.ReplaceAllStringFunc(text, func(m string) string {
		parts := mdLink.FindStringSubmatch(m)
		image, label, target := parts[1], parts[2], parts[3]
		switch {
		case image != "":
			return label
		case withScheme.MatchString(target) || strings.HasPrefix(target, "/"):
			return m
		case strings.HasPrefix(target, "#"):
			return "[" + label + "](" + page + target + ")"
		}
		file, fragment, _ := strings.Cut(target, "#")
		resolved := path.Join(dir, file)
		if resolved == ".." || strings.HasPrefix(resolved, "../") {
			return label
		}
		link := pageLink(strings.TrimSuffix(resolved, ".md"))
		if fragment != "" {
			link += "#" + fragment
		}
		return "[" + label + "](" + link + ")"
	})
}

// plain is text without its links' targets, so the words of a path do
// not count.
func plain(text string) string { return mdLink.ReplaceAllString(text, "$2") }

// slugSpecial are the characters VitePress's slugify (@mdit-vue/shared)
// turns into a dash.
var slugSpecial = regexp.MustCompile("[\\s~`!@#$%^&*()\\-_+=\\[\\]{}|\\\\;:\"'“”‘’<>,.?/]+")

// anchor is the id VitePress gives a heading: decomposed and without
// combining marks and control characters, runs of special characters a
// dash, none at either end, a leading digit behind an underscore, in
// lower case.
func anchor(heading string) string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(heading) {
		if !unicode.Is(unicode.Mn, r) && !unicode.IsControl(r) {
			b.WriteRune(r)
		}
	}
	s := strings.Trim(slugSpecial.ReplaceAllString(b.String(), "-"), "-")
	if s != "" && s[0] >= '0' && s[0] <= '9' {
		s = "_" + s
	}
	return strings.ToLower(s)
}
