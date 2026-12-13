// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mentions

import (
	"regexp"
	"slices"
	"strings"

	"uuid"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// A mention is the token <@user-id> in a message's Markdown: an account id
// survives renames, and CommonMark reads it as plain text (no tag, no
// autolink), so any renderer shows it as written. <@channel> and <@here>
// mention a whole channel the same way, <@group:group-id> a group (ADR
// 0014); Slack's <!channel> would read as an HTML declaration and vanish. Tokens count only in text, never in
// code or raw HTML: the server reads the Markdown with a CommonMark and
// GFM parser, as the web app's remark does (docs/explanation/frontend.md).
var (
	mentionToken = regexp.MustCompile(`<@(channel|here|(?:group:)?[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})>`)
	markdownRead = goldmark.New(goldmark.WithExtensions(extension.GFM))
)

// maxParsed is how many distinct people a text's tokens name before the
// rest are ignored: twice MaxMentions leaves room for those dropped as
// the author or as no reader of the channel, and bounds the account
// lookup however many tokens a text holds.
const maxParsed = 2 * MaxMentions

// Set is who a text mentions: people, and maybe the whole channel.
type Set struct {
	People []uuid.UUID
	// Named are the accounts the text names itself, the author left out,
	// before the channel's reach drops anyone and without whom a broadcast
	// adds: only they can ask an assistant, and answers.Asker.ToAnswer tells the author
	// which of them it did not ask.
	Named     []uuid.UUID
	Broadcast chat.Broadcast
	// Groups are the groups the text names, at most maxParsedGroups.
	Groups []uuid.UUID
}

// Parse returns the distinct accounts a text mentions, in order,
// at most maxParsed, the distinct groups, at most maxParsedGroups,
// and its broadcast: <@channel> over <@here>. A token
// counts only where it stands in the source as written, in text: not in
// code, raw HTML or an image's alt text, not spelt with entities
// (&lt;@…&gt;) and not after a backslash. The web app's remarkMentions reads the same rule, and
// testdata/mention-tokens.json holds the cases both sides run.
func Parse(markdown string) Set {
	var out Set
	countedTokens([]byte(markdown), func(_ int, token string) { out.add(token) })
	return out
}

// countedTokens calls visit with the offset and name of each token that
// counts, in the order they stand: Parse reads them, quoteText
// escapes them.
func countedTokens(source []byte, visit func(at int, token string)) {
	tokensOf(source, mentionToken, visit)
}

// tokensOf calls visit with the offset and first group of each match of
// pattern that stands where a token counts, in order.
func tokensOf(source []byte, pattern *regexp.Regexp, visit func(at int, token string)) {
	textSpans(source, func(start, stop int) { visitTokens(source, pattern, start, stop, visit) })
}

// textSpans calls visit with each span of source that Markdown reads as
// text, in order: never code, raw HTML or an image's alt text.
func textSpans(source []byte, visit func(start, stop int)) {
	doc := markdownRead.Parser().Parse(text.NewReader(source))
	start, stop := -1, -1
	flush := func() {
		if start >= 0 {
			visit(start, stop)
		}
		start = -1
	}
	// A run of text nodes is read as one span of the source, since the
	// parser splits text where a token's < might have begun markup.
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if t, ok := n.(*ast.Text); ok {
			if start < 0 {
				start = t.Segment.Start
			}
			stop = t.Segment.Stop
			return ast.WalkContinue, nil
		}
		flush()
		switch n.Kind() {
		case ast.KindCodeSpan, ast.KindCodeBlock, ast.KindFencedCodeBlock, ast.KindHTMLBlock, ast.KindRawHTML, ast.KindImage:
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	flush()
}

// visitTokens visits the matches of pattern in source[start:stop] that no
// backslash escapes.
func visitTokens(source []byte, pattern *regexp.Regexp, start, stop int, visit func(at int, token string)) {
	for _, loc := range pattern.FindAllSubmatchIndex(source[start:stop], -1) {
		at := start + loc[0]
		if at > 0 && source[at-1] == '\\' {
			continue
		}
		visit(at, string(source[start+loc[2]:start+loc[3]]))
	}
}

// IDs returns the distinct people and groups markdown mentions,
// in order, by the rule Parse reads: a token in code, raw HTML or
// an image's alt text, or escaped, mentions nobody. Other modules read a
// message's mentions with it, never with a pattern of their own.
func IDs(markdown string) (people, groups []uuid.UUID) {
	countedTokens([]byte(markdown), func(_ int, token string) {
		switch id, group, ok := mentionedID(token); {
		case !ok:
		case group && !slices.Contains(groups, id):
			groups = append(groups, id)
		case !group && !slices.Contains(people, id):
			people = append(people, id)
		}
	})
	return people, groups
}

// mentionedID is the account or group (group) a token names; not ok for
// a broadcast.
func mentionedID(token string) (id uuid.UUID, group, ok bool) {
	g, group := strings.CutPrefix(token, "group:")
	id, err := uuid.Parse(g)
	return id, group, err == nil
}

func (m *Set) add(token string) {
	switch b := chat.Broadcast(token); b {
	case chat.BroadcastChannel, chat.BroadcastHere:
		if m.Broadcast != chat.BroadcastChannel {
			m.Broadcast = b
		}
		return
	}
	id, group, ok := mentionedID(token)
	switch {
	case !ok:
	case group && len(m.Groups) < maxParsedGroups && !slices.Contains(m.Groups, id):
		m.Groups = append(m.Groups, id)
	case !group && len(m.People) < maxParsed && !slices.Contains(m.People, id):
		m.People = append(m.People, id)
	}
}

// Escape puts a backslash before every token in text that would
// mention someone, until none does, as a quote does (quoteText): a text
// from outside the workspace mentions, broadcasts to and asks nobody here.
func Escape(text string) string {
	for range len(text) + 1 {
		at := countedIn(text, len(text))
		if len(at) == 0 {
			break
		}
		text = escapeAt(text, at)
	}
	return text
}

// Replace writes every token in text that counts as what name
// returns for it (a person's or group's id, "channel" or "here"): the
// other side of a shared channel reads names, not ids it cannot resolve.
func Replace(text string, name func(token string) string) string {
	return ReplaceMatches(text, mentionToken, name)
}

// ReplaceMatches is Replace for tokens of a caller's own, which pattern
// matches as <@token> with the token its first group, such as the refs
// of people an assistant writes: read by the rule a token counts by,
// never in code, raw HTML or an image's alt text, nor after a backslash.
func ReplaceMatches(text string, pattern *regexp.Regexp, name func(token string) string) string {
	type found struct {
		at    int
		token string
	}
	var tokens []found
	tokensOf([]byte(text), pattern, func(at int, token string) { tokens = append(tokens, found{at, token}) })
	var b strings.Builder
	last := 0
	for _, t := range tokens {
		b.WriteString(text[last:t.at])
		b.WriteString(name(t.token))
		last = t.at + len("<@") + len(t.token) + len(">")
	}
	b.WriteString(text[last:])
	return b.String()
}
