// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package markdown

import (
	"bytes"
	"slices"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extended "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

const (
	// maxWork is how much the parser does for one text at most, in bytes it
	// may look at: a tenth of a second or so. A text of ordinary markup
	// takes some ten times its own length.
	maxWork = 60_000_000
	// cellWork is what one cell of a table counts, which is a node.
	cellWork = 500
	// freeMarks is how much inline markup a block holds without being
	// counted. For each mark beyond, the parser may read the block to its
	// end.
	freeMarks = 100
)

// meter is what the parser did so far for one text. It counts the parser's
// own calls (metered, meteredText, marks), so nothing here has to read the
// text as the parser does.
type meter struct {
	work int
	// notes is how many footnotes there are, which each link to one goes
	// through.
	notes int
	// block is the one whose inline markup is read, of size bytes, with
	// marks of it so far.
	block       ast.Node
	size, marks int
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

// marks is an inline parser that parses nothing and counts what others may.
type marks struct{}

// Trigger implements parser.InlineParser.
func (marks) Trigger() []byte { return []byte("[]!<(`*_~") }

// Parse implements parser.InlineParser.
func (marks) Parse(block ast.Node, r text.Reader, pc parser.Context) ast.Node {
	m := meterOf(pc)
	if m.block != block {
		m.block, m.marks, m.size = block, 0, 0
		if lines := block.Lines(); lines.Len() > 0 {
			m.size = lines.At(lines.Len()-1).Stop - lines.At(0).Start
		}
	}
	if m.marks++; m.marks > freeMarks {
		m.add(m.size)
	}
	if r.Peek() == '[' {
		m.add(m.notes)
	}
	return nil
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
	return parser.NewParser(
		parser.WithBlockParsers(blocks...),
		parser.WithInlineParsers(slices.Concat(parser.DefaultInlineParsers(), []util.PrioritizedValue{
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
