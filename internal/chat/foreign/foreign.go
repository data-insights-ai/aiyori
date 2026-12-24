// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package foreign finds, in what automation writes, the URLs and mentions
// that came from no person who may post in the channel
// (docs/explanation/documents-and-polls.md, "Foreign input does not act
// unseen"): the record and the documents make such a change a proposal.
package foreign

import (
	"crypto/sha256"
	"encoding/hex"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"uuid"

	"github.com/yuin/goldmark/ast"

	"github.com/data-insights-ai/aiyori/internal/chat/markdown"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
)

// OriginKind is what a text of a run's material is.
type OriginKind string

// The kinds of material (docs/explanation/documents-and-polls.md,
// "Foreign input does not act unseen").
const (
	// OriginMessage is a message of a conversation, by its id: the
	// record reads it again and trusts it only when its author is a
	// person who may post in the channel, never a relayed copy.
	OriginMessage OriginKind = "message"
	// OriginTrigger is what started a workflow run (a webhook's body, a
	// form's values) beside the messages it names.
	OriginTrigger OriginKind = "trigger"
	// OriginToolResult is what a tool or a connector answered.
	OriginToolResult OriginKind = "toolResult"
	// OriginFile is a file a run read.
	OriginFile OriginKind = "file"
	// OriginInstruction is what a person wrote for the run: a workflow
	// step's text as its owner wrote it, without the values it names.
	OriginInstruction OriginKind = "instruction"
)

// Origin is where a text of a run's material came from, which a proposal
// from foreign input names: its kind, and a message's id, which the
// record keeps only for a message of the entry's channel (no reader of
// the channel learns of what they cannot read).
type Origin struct {
	Kind OriginKind `json:"kind"`
	ID   string     `json:"id,omitempty"`
}

// Material is one text a run read or was given: where it came from and
// the person who wrote it, zero when no person did (a tool result, a
// file, a webhook's body, a model's output, a relayed message).
type Material struct {
	Origin Origin    `json:"origin"`
	Text   string    `json:"text,omitempty"`
	Author uuid.UUID `json:"author,omitzero"`
}

// Found is a URL or mention of an entry that its run's material carries
// only in text no person who may post in the channel wrote: Value is the
// URL normalised (NormalURL) or the mention's token, From the texts that
// carry it, none when the run itself wrote it.
type Found struct {
	Value string   `json:"value"`
	From  []Origin `json:"from,omitempty"`
}

// MaxFound is how many foreign values an entry keeps, and how many texts
// it names for each, the first found (the contract's maxItems): one is
// enough to make it a proposal, the rest only bound what is stored.
const MaxFound = 50

// urlPattern finds what a reader would open as a link: anything with a
// scheme, and a bare www. host as GitHub Flavored Markdown links it. It
// reads the raw text, code included, so nothing slips past as "not a
// link" that a reader may still copy, and runs to whitespace or "<" as
// the GFM spec's extended autolink does: a quote, backtick or ">" before
// an "@" is user information that hides the real host, never the URL's
// end (trimURL drops one that ends it).
var urlPattern = regexp.MustCompile(`(?i)(?:\b[a-z][a-z0-9+.-]*://|\bwww\.)[^\s<]+`)

// schemePattern finds a URL of every scheme the web app's renderer keeps
// (react-markdown's defaultUrlTransform: http, https, irc, ircs, mailto,
// xmpp) with or without slashes: a browser opens http:evil.example/pay
// and https:/\evil.example as http(s)://evil.example.
var schemePattern = regexp.MustCompile(`(?i)\b(?:https?|ircs?|mailto|xmpp):[^\s<]+`)

// relativePattern and emailPattern find in the raw text what a reader
// opens or writes to without a scheme: a protocol-relative link
// (//host/path, not the path after a scheme's "://"), and an email
// address, in code or raw HTML too.
var (
	relativePattern = regexp.MustCompile(`(?im)(?:^|[^:/\w])(//[a-z0-9-]+(?:\.[a-z0-9-]+)+[^\s<]*)`)
	emailPattern    = regexp.MustCompile(`(?i)[a-z0-9.!#$%&'*+/=?^_{|}~-]+@[a-z0-9-]+(?:\.[a-z0-9-]+)+`)
)

// Find returns the URLs and mentions of an entry's text, and its
// owner when automation chose them (owner; zero when a person did or
// there is none), that no text of material trusted carries: each with
// the texts that do carry it. trusted says whether a person who may post
// in the channel wrote a text; it is asked only for texts that carry one
// of the entry's values. An owner counts as named where a trusted text
// mentions them or they wrote it.
func Find(text string, owner uuid.UUID, material []Material, trusted func(Material) bool) []Found {
	values := Values(text)
	if owner != (uuid.UUID{}) {
		if m := MentionOf(owner); !slices.Contains(values, m) {
			values = append(values, m)
		}
	}
	return FindValues(values, material, trusted)
}

// Values are the distinct URLs, normalised (NormalURL), and mentions of a
// Markdown text. A text too costly to read (markdown.ErrCostly) has one
// more, itself, which only the same text carries.
func Values(text string) []string {
	return append(urlsOf(text), mentionsOf(text)...)
}

// ValuesShown are the values of a text that is no Markdown: its links as
// they open, its mentions' tokens, and the URLs a reader may copy from its
// words. A link counts whole, whatever would end it in Markdown.
func ValuesShown(words string, links, mentions []string) []string {
	var out distinct
	for _, l := range links {
		out.addURL(l)
	}
	scan(words, out.addURL)
	for _, m := range mentions {
		out.add(m)
	}
	return out.values
}

// distinct are values in the order they came, each once.
type distinct struct {
	values []string
	has    map[string]bool
}

func (d *distinct) add(v string) {
	if v == "" || d.has[v] {
		return
	}
	if d.has == nil {
		d.has = map[string]bool{}
	}
	d.has[v] = true
	d.values = append(d.values, v)
}

func (d *distinct) addURL(raw string) { d.add(NormalURL(raw)) }

// FindValues is Find for values its caller read (Values).
func FindValues(values []string, material []Material, trusted func(Material) bool) []Found {
	if len(values) == 0 {
		return nil
	}
	carried := make([]map[string]bool, len(material))
	for i, m := range material {
		carried[i] = map[string]bool{}
		for _, v := range Values(m.Text) {
			carried[i][v] = true
		}
		if m.Author != (uuid.UUID{}) {
			carried[i][MentionOf(m.Author)] = true
		}
	}
	isTrusted := map[int]bool{}
	trustedAt := func(i int) bool {
		t, asked := isTrusted[i]
		if !asked {
			t = trusted(material[i])
			isTrusted[i] = t
		}
		return t
	}
	var out []Found
	for _, v := range values {
		if f, foreign := carriedBy(v, material, carried, trustedAt); foreign {
			out = append(out, f)
		}
		if len(out) == MaxFound {
			break
		}
	}
	return out
}

// carriedBy is v with the texts of material that carry it, and whether
// it is foreign: no trusted text carries it.
func carriedBy(v string, material []Material, carried []map[string]bool, trusted func(int) bool) (Found, bool) {
	f := Found{Value: v}
	for i, m := range material {
		if !carried[i][v] {
			continue
		}
		if trusted(i) {
			return Found{}, false
		}
		// Past the cap a text is still asked whether it vouches for v. Texts
		// named alike (two tool results, by their kind) are named once.
		if len(f.From) < MaxFound && !slices.Contains(f.From, m.Origin) {
			f.From = append(f.From, m.Origin)
		}
	}
	return f, true
}

// urlsOf are the distinct URLs of text, normalised: every link
// destination as the web app renders the text (GitHub Flavored Markdown:
// links, images, autolinks, www. hosts, bare and mailto emails,
// protocol-relative links), and what urlPattern finds in the raw text,
// code included, which a reader may still copy. The parser reads a link
// as far as the renderer does, so user information that hides its host
// (https://good.example'@evil.example) stays part of it.
func urlsOf(text string) []string {
	var out distinct
	add := out.addURL
	// Where goldmark's reading and the web app's may differ (lines of only
	// Unicode whitespace, which lines.ts blanks outside fences only), both
	// readings count: a disagreement can only add links.
	read := linksOf(text, add)
	if blanked := blankLines(text); blanked != text {
		read = linksOf(blanked, add) && read
	}
	if !read {
		// Its links are unknown, not none.
		sum := sha256.Sum256([]byte(text))
		out.add("markup:" + hex.EncodeToString(sum[:8]))
	}
	scan(text, add)
	if plain := decoded(text); plain != text {
		scan(plain, add)
	}
	return out.values
}

// linksOf calls add with every link destination of text as goldmark
// parses it: autolinks, links and images; false for a text it does not
// parse (markdown.ErrCostly).
func linksOf(text string, add func(string)) bool {
	src := []byte(text)
	// Read as the web app renders it, as chat reads it for mentions.
	doc, err := markdown.Read(src)
	if err != nil {
		return false
	}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.AutoLink:
			u := string(n.URL(src))
			if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(u), "mailto:") {
				u = "mailto:" + u
			}
			add(u)
		case *ast.Link:
			addDestination(n.Destination, add)
		case *ast.Image:
			addDestination(n.Destination, add)
		}
		return ast.WalkContinue, nil
	})
	return true
}

// addDestination adds a link's destination as the browser opens it, and,
// where decoding changed it, as written too: should the decoding here and
// the renderer's ever differ, the written one still counts.
func addDestination(raw []byte, add func(string)) {
	plain := decoded(string(raw))
	add(plain)
	if plain != string(raw) {
		add(string(raw))
	}
}

// scan calls add with what the patterns find in the raw text: URLs with a
// scheme or www., protocol-relative links and email addresses.
func scan(text string, add func(string)) {
	for _, raw := range urlPattern.FindAllString(text, -1) {
		add(trimURL(raw))
	}
	for _, raw := range schemePattern.FindAllString(text, -1) {
		add(trimURL(raw))
	}
	for _, m := range relativePattern.FindAllStringSubmatch(text, -1) {
		add(trimURL(m[1]))
	}
	for _, addr := range emailPattern.FindAllString(text, -1) {
		add("mailto:" + trimURL(addr))
	}
}

// blankLines is text with each line of only whitespace, Unicode's
// included (U+00A0, U+3000), made empty: the web app reads such a line as
// blank, which ends an HTML block (lines.ts), and goldmark would read the
// Markdown after it as part of that block, never as a link.
func blankLines(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if strings.TrimFunc(l, func(r rune) bool { return unicode.IsSpace(r) || r == byteOrderMark }) == "" {
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}

// decoded is text as CommonMark decodes a destination: goldmark keeps it
// as written, so its backslash escapes and entities are resolved here, or
// every encoded URL would compare as the same few characters. An escaped
// character stays literal and starts no entity, and an entity counts only
// with its ";" (entityPattern), as the web app's renderer reads them.
func decoded(text string) string {
	var b strings.Builder
	for i := 0; i < len(text); {
		switch {
		case text[i] == '\\' && i+1 < len(text) && strings.IndexByte(asciiPunctuation, text[i+1]) >= 0:
			b.WriteByte(text[i+1])
			i += 2
		case text[i] == '&':
			entity := entityPattern.FindString(text[i:])
			if entity == "" {
				entity = "&"
			}
			b.WriteString(html.UnescapeString(entity))
			i += len(entity)
		default:
			b.WriteByte(text[i])
			i++
		}
	}
	return b.String()
}

// entityPattern is an entity CommonMark resolves: a decimal or hex
// character reference, or a name, each ended by ";".
var entityPattern = regexp.MustCompile(`^&(?:#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|[A-Za-z][A-Za-z0-9]{1,31});`)

// byteOrderMark is whitespace to JavaScript's trim, as lines.ts reads a
// blank line, though not to unicode.IsSpace.
const byteOrderMark = 0xFEFF

// asciiPunctuation is what a backslash escapes in CommonMark.
const asciiPunctuation = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"

// trimURL drops what ends a sentence or a Markdown link after a URL: a
// trailing punctuation mark, and a closing bracket the URL does not open.
func trimURL(raw string) string {
	opens := func(open, shut string) int { return strings.Count(raw, open) - strings.Count(raw, shut) }
	round, square := opens("(", ")"), opens("[", "]")
	for raw != "" {
		last := raw[len(raw)-1]
		switch {
		case strings.IndexByte(".,;:!?*_~\"'`>", last) >= 0:
		case last == ')' && round < 0:
			round++
		case last == ']' && square < 0:
			square++
		default:
			return raw
		}
		raw = raw[:len(raw)-1]
	}
	return raw
}

// NormalURL is a URL as the foreign-input rule compares it: scheme and
// host in lower case, without fragment and trailing slash; a bare www.
// host gets http, as GitHub Flavored Markdown links it.
func NormalURL(raw string) string {
	if strings.HasPrefix(strings.ToLower(raw), "www.") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		// Kept whole: cut at "#", any two texts that differ only after it
		// would compare as one.
		return strings.TrimRight(strings.ToLower(raw), "/")
	}
	u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	u.Fragment, u.RawFragment = "", ""
	return strings.TrimRight(u.String(), "/")
}

// mentionsOf are the tokens of the people, groups and broadcast text
// mentions, as chat counts them (mentions.Parse).
func mentionsOf(text string) []string {
	set := mentions.Parse(text)
	out := make([]string, 0, len(set.People)+len(set.Groups)+1)
	for _, id := range set.People {
		out = append(out, MentionOf(id))
	}
	for _, id := range set.Groups {
		out = append(out, "<@group:"+id.String()+">")
	}
	if set.Broadcast != "" {
		out = append(out, "<@"+string(set.Broadcast)+">")
	}
	return out
}

// MentionOf is the token that mentions id, as Values finds it.
func MentionOf(id uuid.UUID) string { return "<@" + id.String() + ">" }
