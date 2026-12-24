// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package markdown

import (
	"bytes"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

const (
	// maxNesting is how many quotes and lists one line opens at most.
	maxNesting = 100
	// maxCells is how many cells the tables hold at most: the parser fills
	// each row up to the columns of the first.
	maxCells = 100_000
	// maxDefined is how many link definitions times the lines of their
	// paragraph there are at most: the parser copies the lines for each.
	maxDefined = 4_000_000
	// freeMarks is how much markup a block holds without being counted. For
	// each mark beyond, the parser may read the block to its end: maxWork is
	// how many bytes that is at most.
	freeMarks = 100
	maxWork   = 60_000_000
)

// shallow reports whether the lines of source open few quotes and lists and
// its tables are small, which the parser reads before any inline markup.
func shallow(source []byte) bool {
	cells, rows, columns, defined := 0, 0, 0, 0
	for line := range bytes.Lines(source) {
		rest, depth := opened(line)
		if depth > maxNesting {
			return false
		}
		if len(bytes.TrimSpace(line)) == 0 {
			rows, columns, defined = 0, 0, 0
			continue
		}
		cells -= rows * columns
		rows++
		if delimits(rest) {
			columns = max(columns, bytes.Count(rest, []byte("|"))+1)
		}
		if bytes.HasPrefix(rest, []byte("[")) && bytes.Contains(rest, []byte("]:")) {
			defined++
		}
		if cells += rows * columns; cells > maxCells || defined*rows > maxDefined {
			return false
		}
	}
	return true
}

// opened is line behind the quotes and lists it opens, and how many.
func opened(line []byte) (rest []byte, depth int) {
	for i := 0; i < len(line); {
		digits := 0
		for i+digits < len(line) && line[i+digits] >= '0' && line[i+digits] <= '9' {
			digits++
		}
		spaced := func(at int) bool { return at < len(line) && (line[at] == ' ' || line[at] == '\t') }
		switch c := line[i]; {
		case c == ' ' || c == '\t':
			i++
		case c == '>':
			i, depth = i+1, depth+1
		case (c == '-' || c == '+' || c == '*') && spaced(i+1):
			i, depth = i+2, depth+1
		case digits > 0 && i+digits < len(line) && (line[i+digits] == '.' || line[i+digits] == ')') && spaced(i+digits+1):
			i, depth = i+digits+2, depth+1
		default:
			return line[i:], depth
		}
	}
	return nil, depth
}

// delimits reports whether a line may set a table's columns.
func delimits(line []byte) bool {
	return bytes.IndexByte(line, '-') >= 0 && len(bytes.Trim(line, "|:- \t\r\n")) == 0
}

// meter is an inline parser that parses nothing: it counts the markup of
// each block and ends the parsing of a text that has too much in one.
type meter struct{}

// Trigger implements parser.InlineParser.
func (meter) Trigger() []byte { return []byte("[]!<(`*_~") }

type metered struct {
	block             ast.Node
	size, marks, work int
}

var meterKey = parser.NewContextKey()

// Parse implements parser.InlineParser.
func (meter) Parse(block ast.Node, _ text.Reader, pc parser.Context) ast.Node {
	m, ok := pc.Get(meterKey).(*metered)
	if !ok {
		m = &metered{}
		pc.Set(meterKey, m)
	}
	if m.block != block {
		m.block, m.marks, m.size = block, 0, 0
		if lines := block.Lines(); lines.Len() > 0 {
			m.size = lines.At(lines.Len()-1).Stop - lines.At(0).Start
		}
	}
	m.marks++
	if m.marks > freeMarks {
		m.work += m.size
	}
	if m.work > maxWork {
		panic(ErrCostly)
	}
	return nil
}
