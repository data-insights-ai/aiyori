// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package markdown

import (
	"bytes"
	"slices"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extended "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

const (
	// maxWork is how much the parser does for one text at most, in bytes it
	// may look at: up to a second. A text of ordinary markup of a message's
	// size takes less than half of it (TestALongTextIsRead).
	maxWork = 60_000_000
	// cellWork is what one cell of a table counts, which is a node.
	cellWork = 500
	// emphasisWork is what going past one mark of emphasis counts, and
	// addressWork a byte of a link's address: both take longer than a byte
	// of a line.
	emphasisWork, addressWork = 4, 3
	// linesPerByte is how many lines count as a byte where the parser goes
	// through those of the block for the text of a label.
	linesPerByte = 2
)

// meter is what the parser did so far for one text. It counts the parser's
// own calls (metered, meteredText, marks, meteredInline), so nothing here
// has to read the text as the parser does.
type meter struct {
	work int
	// notes is how many footnotes there are, which each link to one goes
	// through.
	notes int
	// block is the one whose inline markup is read, from start to stop in
	// the source.
	block       ast.Node
	start, stop int
	// emphasis is how many marks of emphasis it has so far, and labels
	// where its open "[" stand.
	emphasis int
	labels   []int
}

var meterKey = parser.NewContextKey()

func meterOf(pc parser.Context) *meter {
	m, ok := pc.Get(meterKey).(*meter)
	if !ok {
		m = &meter{}
		pc.Set(meterKey, m)
	}
	return m
}

// add ends the parsing of a text that takes too much, which the parser has
// no other way to do; Read recovers.
func (m *meter) add(work int) {
	if m.work += work; m.work > maxWork {
		panic(ErrCostly)
	}
}

// metered is a parser of blocks: each call looks at most at the rest of its
// line, and each line calls every block that is open.
type metered struct{ parser.BlockParser }

func (p metered) Open(parent ast.Node, r text.Reader, pc parser.Context) (ast.Node, parser.State) {
	m := meterOf(pc)
	m.add(rest(r))
	n, state := p.BlockParser.Open(parent, r, pc)
	if n != nil && n.Kind() == extended.KindFootnote {
		m.notes++
	}
	return n, state
}

func (p metered) Continue(n ast.Node, r text.Reader, pc parser.Context) parser.State {
	meterOf(pc).add(rest(r))
	return p.BlockParser.Continue(n, r, pc)
}

func rest(r text.Reader) int {
	line, _ := r.PeekLine()
	return len(line) + 1
}

// meteredText is what reads link definitions and tables in a paragraph: it
// copies the lines for each definition, and fills each row of a table up to
// the columns of its head.
type meteredText struct{ parser.ParagraphTransformer }

func (p meteredText) Transform(n *ast.Paragraph, r text.Reader, pc parser.Context) {
	lines, defined, columns := n.Lines(), 0, 0
	for i := range lines.Len() {
		at := lines.At(i)
		line := at.Value(r.Source())
		defined += bytes.Count(line, []byte("]:"))
		if bytes.IndexByte(line, '-') >= 0 && len(bytes.Trim(line, "|:- \t\r\n")) == 0 {
			columns = max(columns, bytes.Count(line, []byte("|"))+1)
		}
	}
	meterOf(pc).add(lines.Len() * (defined + columns*cellWork))
	p.ParagraphTransformer.Transform(n, r, pc)
}

// marks is an inline parser that parses nothing and counts what others do
// at a mark where that does not depend on what they find.
type marks struct{}

// Trigger implements parser.InlineParser.
func (marks) Trigger() []byte { return []byte("[!*_~") }

// Parse implements parser.InlineParser.
func (marks) Parse(block ast.Node, r text.Reader, pc parser.Context) ast.Node {
	m := meterOf(pc)
	m.enter(block)
	line, _ := r.PeekLine()
	switch line[0] {
	case '[', '!':
		if bytes.HasPrefix(bytes.TrimPrefix(line, []byte("!")), []byte("[^")) {
			m.add(m.notes + block.Lines().Len()/linesPerByte)
		}
	default:
		// An address may begin at each, and one that may close looks for its
		// partner among those before.
		m.emphasis++
		m.add(upTo(line, " \t\r\n<>[](),:;\"\\"))
		if !plain(r.PrecendingCharacter(), line) {
			m.add(m.emphasis * emphasisWork)
		}
	}
	return nil
}

// plain reports whether line begins with marks that neither open nor close
// anything: underscores within a word, as in foo_bar, or marks with spaces
// on both sides, as in a * b.
func plain(before rune, line []byte) bool {
	after, size := utf8.DecodeRune(bytes.TrimLeft(line, string(line[0])))
	if unicode.IsSpace(before) && (size == 0 || unicode.IsSpace(after)) {
		return true
	}
	letter := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	return line[0] == '_' && letter(before) && letter(after)
}

func (m *meter) enter(block ast.Node) {
	if m.block == block {
		return
	}
	m.block, m.emphasis, m.labels = block, 0, m.labels[:0]
	m.start, m.stop = 0, 0
	if lines := block.Lines(); lines.Len() > 0 {
		m.start, m.stop = lines.At(0).Start, lines.At(lines.Len()-1).Stop
	}
}

// upTo is how much of line stands before any of chars.
func upTo(line []byte, chars string) int {
	if i := bytes.IndexAny(line, chars); i >= 0 {
		return i
	}
	return len(line)
}

// meteredInline is goldmark's parser of links or of code spans: what one
// costs shows only in whether it found something.
type meteredInline struct{ parser.InlineParser }

func (p meteredInline) Parse(parent ast.Node, r text.Reader, pc parser.Context) ast.Node {
	m := meterOf(pc)
	m.enter(parent)
	line, at := r.PeekLine()
	emphasis := pc.LastDelimiter() != nil
	n := p.InlineParser.Parse(parent, r, pc)
	switch {
	case line[0] == '`':
		if n == nil || n.Kind() != ast.KindCodeSpan {
			m.add(m.stop - at.Start) // looked for its end in vain
		}
	case line[0] != ']':
		if n != nil {
			m.labels = append(m.labels, at.Start)
		}
	default:
		m.add(parent.Lines().Len() / linesPerByte)
		m.closes(line[1:], at.Start, n != nil && emphasis)
	}
	return n
}

// CloseBlock implements parser.CloseBlocker.
func (p meteredInline) CloseBlock(parent ast.Node, block text.Reader, pc parser.Context) {
	if c, ok := p.InlineParser.(parser.CloseBlocker); ok {
		c.CloseBlock(parent, block, pc)
	}
}

// closes counts a "]" at a place of the source: the label it ends is gone
// through, what follows is read as an address and a title or as a label,
// and a link with emphasis goes back to the start of the block.
func (m *meter) closes(after []byte, at int, emphasized bool) {
	if last := len(m.labels) - 1; last >= 0 {
		m.add(at - m.labels[last])
		m.labels = m.labels[:last]
	}
	if emphasized {
		m.add(at - m.start)
	}
	if len(after) == 0 {
		return
	}
	switch after[0] {
	case '(':
		m.add(m.target(after[1:], at))
	case '[':
		work := bytes.IndexByte(after, ']')
		if work < 0 {
			work = m.stop - at
		}
		m.add(work)
	}
}

// target is how much is read of what may be a link's address and title.
func (m *meter) target(line []byte, at int) int {
	line = bytes.TrimLeft(line, " \t")
	if len(line) == 0 || line[0] == '\n' || line[0] == '\r' || line[0] == '<' {
		return m.stop - at
	}
	address := addressEnd(line)
	title := bytes.TrimLeft(line[address:], " \t\r\n")
	if address < len(line) && (len(title) == 0 || bytes.IndexByte([]byte("\"'("), title[0]) >= 0) {
		return m.stop - at
	}
	return address * addressWork
}

// addressEnd is where a link's address ends: at a space or at the ")" of
// the link, which one of the address itself is not.
func addressEnd(line []byte) int {
	open := 0
	for i, c := range line {
		switch c {
		case ' ', '\t', '\r', '\n':
			return i
		case '(':
			open++
		case ')':
			if open--; open < 0 {
				return i
			}
		}
	}
	return len(line)
}

// newParser is goldmark's parser with GitHub Flavored Markdown and
// footnotes (extension.GFM, extension.Footnote), metered.
func newParser() parser.Parser {
	blocks := append(parser.DefaultBlockParsers(), util.Prioritized(extension.NewFootnoteBlockParser(), 999))
	for i, b := range blocks {
		blocks[i].Value = metered{b.Value.(parser.BlockParser)}
	}
	paragraphs := append(parser.DefaultParagraphTransformers(), util.Prioritized(extension.NewTableParagraphTransformer(), 200))
	for i, p := range paragraphs {
		paragraphs[i].Value = meteredText{p.Value.(parser.ParagraphTransformer)}
	}
	inlines := parser.DefaultInlineParsers()
	for i, p := range inlines {
		if p.Value == parser.NewLinkParser() || p.Value == parser.NewCodeSpanParser() {
			inlines[i].Value = meteredInline{p.Value.(parser.InlineParser)}
		}
	}
	return parser.NewParser(
		parser.WithBlockParsers(blocks...),
		parser.WithInlineParsers(slices.Concat(inlines, []util.PrioritizedValue{
			util.Prioritized(marks{}, 0),
			util.Prioritized(extension.NewTaskCheckBoxParser(), 0),
			util.Prioritized(extension.NewFootnoteParser(), 101),
			util.Prioritized(extension.NewStrikethroughParser(), 500),
			util.Prioritized(extension.NewLinkifyParser(), 999),
		})...),
		parser.WithParagraphTransformers(paragraphs...),
		parser.WithASTTransformers(
			util.Prioritized(extension.NewTableASTTransformer(), 0),
			util.Prioritized(extension.NewFootnoteASTTransformer(), 999),
		),
	)
}
