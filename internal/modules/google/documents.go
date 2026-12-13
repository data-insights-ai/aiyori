// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package google

import "context"

// Documents reads and edits the structure of a person's Google Docs,
// Sheets and Slides with their access token (internal/google), which a
// file's text alone (Drive) does not show: where each paragraph is, the
// cells of a range, each slide's shapes. A token the tool refuses is
// ErrGrantRefused; a file they cannot open is ErrNotFound; an edit the
// tool refuses is ErrInvalidInput with its reason.
type Documents interface {
	Document(ctx context.Context, access, id string) (Document, error)
	EditDocument(ctx context.Context, access, id string, edits []DocumentEdit) error
	// Spreadsheet is a spreadsheet's sheets and the values of ranges (A1
	// notation), the first sheet's used cells when ranges is empty.
	Spreadsheet(ctx context.Context, access, id string, ranges []string) (Spreadsheet, error)
	// EditSpreadsheet enters values as they are, text that starts with
	// = too; with formulas as a person types them, which runs formulas
	// (IMPORTDATA, IMAGE fetch URLs).
	EditSpreadsheet(ctx context.Context, access, id string, edits []SheetEdit, formulas bool) error
	Presentation(ctx context.Context, access, id string) (Presentation, error)
	EditPresentation(ctx context.Context, access, id string, edits []SlideEdit) error
}

// Document is a Google document: its title and its body's paragraphs
// and tables in their order, each with the indexes an edit names.
type Document struct {
	ID     string
	Title  string
	Blocks []DocumentBlock
	// End is the index after the body's last character.
	End int
}

// DocumentBlock is a paragraph (Style: NORMAL_TEXT, TITLE, HEADING_1 …)
// or a table (Table, its text by cell) from Start to End.
type DocumentBlock struct {
	Start, End int
	Style      string
	Text       string
	Table      bool
}

// The edits of a document, a spreadsheet and a presentation (Op).
const (
	// EditInsert inserts Text at Index (a document), at the end of the
	// body when Index is 0.
	EditInsert = "insert"
	// EditReplace replaces every Find with Text (a document, a
	// presentation).
	EditReplace = "replace"
	// EditDelete deletes Start to End (a document), or ObjectID (a
	// presentation's slide or shape).
	EditDelete = "delete"
	// EditStyle sets the paragraph style Style from Start to End (a
	// document).
	EditStyle = "style"
	// EditSet writes Values into Range (a spreadsheet).
	EditSet = "set"
	// EditAppend appends Values as rows after the table in Range (a
	// spreadsheet).
	EditAppend = "append"
	// EditClear clears Range's values (a spreadsheet).
	EditClear = "clear"
	// EditAddSheet adds a sheet named Title (a spreadsheet).
	EditAddSheet = "addSheet"
	// EditSetText replaces the text of the shape ObjectID (a
	// presentation).
	EditSetText = "setText"
	// EditAddSlide adds a slide with Title and Text in its placeholders (a
	// presentation), after the last.
	EditAddSlide = "addSlide"
)

// DocumentEdit is one edit of a document, applied in order.
type DocumentEdit struct {
	Op        string `json:"op"`
	Index     int    `json:"index,omitzero"`
	Start     int    `json:"start,omitzero"`
	End       int    `json:"end,omitzero"`
	Text      string `json:"text,omitzero"`
	Find      string `json:"find,omitzero"`
	MatchCase bool   `json:"matchCase,omitzero"`
	Style     string `json:"style,omitzero"`
}

// Spreadsheet is a spreadsheet's sheets and the values read.
type Spreadsheet struct {
	ID     string
	Title  string
	Sheets []Sheet
	Ranges []SheetRange
}

// Sheet is one sheet: its id, title and size.
type Sheet struct {
	ID            int
	Title         string
	Rows, Columns int
}

// SheetRange is a range's values as shown, row by row.
type SheetRange struct {
	Range  string
	Values [][]string
}

// SheetEdit is one edit of a spreadsheet, applied in order. Values are
// entered as a person types them: a formula starting with = is one.
type SheetEdit struct {
	Op     string     `json:"op"`
	Range  string     `json:"range,omitzero"`
	Values [][]string `json:"values,omitzero"`
	Title  string     `json:"title,omitzero"`
}

// Presentation is a presentation's slides with their shapes.
type Presentation struct {
	ID     string
	Title  string
	Slides []Slide
}

// Slide is a slide and its shapes and tables with their text.
type Slide struct {
	ID       string
	Elements []SlideElement
}

// SlideElement is a shape (Kind: its type, or a placeholder's, such as
// TITLE or BODY), a table or an image on a slide.
type SlideElement struct {
	ID   string
	Kind string
	Text string
}

// SlideEdit is one edit of a presentation, applied in order.
type SlideEdit struct {
	Op        string `json:"op"`
	ObjectID  string `json:"objectId,omitzero"`
	Find      string `json:"find,omitzero"`
	MatchCase bool   `json:"matchCase,omitzero"`
	Text      string `json:"text,omitzero"`
	Title     string `json:"title,omitzero"`
	// HasText says the shape has text now, which setText deletes first
	// (Google refuses to delete none); the service sets it from the
	// presentation it read.
	HasText bool `json:"-"`
}
