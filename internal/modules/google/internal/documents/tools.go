// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// Tools are the documents' tools, which the connectors module offers a
// run of a person who let Aiyori edit their documents (Google, a built-in
// connector there) and the module's provider calls.
type Tools struct{ s *Service }

// NewTools offers the documents through s.
func NewTools(s *Service) Tools { return Tools{s} }

// kinds are the kind each tool reads or edits, and whether it edits.
var kinds = map[string]struct {
	kind  Kind
	edits bool
}{
	google.ToolDocsRead: {KindDocument, false}, google.ToolDocsEdit: {KindDocument, true},
	google.ToolSheetsRead: {KindSpreadsheet, false}, google.ToolSheetsEdit: {KindSpreadsheet, true},
	google.ToolSlidesRead: {KindPresentation, false}, google.ToolSlidesEdit: {KindPresentation, true},
}

// toolIn is the tools' input; edits are of the tool's kind.
type toolIn struct {
	Account string         `json:"account"`
	FileID  string         `json:"fileId"`
	Ranges  []string       `json:"ranges"`
	Edits   jsontext.Value `json:"edits"`
	// Formulas is sheets_edit's, which then always asks the person.
	Formulas bool `json:"formulas"`
}

// Call reads or edits a file for the run's person, in the account the
// input names of theirs; an edit the person confirmed (the assistant
// module asks them first). module.ErrUnknownTool for another tool.
func (t Tools) Call(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value) (module.ToolResult, error) {
	k, ok := kinds[name]
	if !ok {
		return module.ToolResult{}, module.ErrUnknownTool
	}
	var in toolIn
	if err := json.Unmarshal(input, &in); err != nil {
		return module.ToolResult{}, explained(google.Invalid("input", "fileId and the tool's fields"))
	}
	if !k.edits {
		f, err := t.s.ReadOf(ctx, at.PersonID, in.Account, k.kind, in.FileID, in.Ranges)
		if err != nil {
			return module.ToolResult{}, explained(err)
		}
		b, err := json.Marshal(Shown(f))
		return module.ToolResult{Text: string(b), Read: []module.ToolSource{{Name: f.title(), Link: f.Link}}}, err
	}
	e, err := EditOf(k.kind, in.Account, in.FileID, in.Edits)
	if err != nil {
		return module.ToolResult{}, explained(err)
	}
	e.Formulas = in.Formulas && k.kind == KindSpreadsheet
	done, err := t.s.Edit(ctx, google.ToolWriter(at), e)
	if err != nil {
		return module.ToolResult{}, explained(err)
	}
	b, err := json.Marshal(map[string]any{"account": done.Account, "link": done.Link, "edits": done.Edits})
	return module.ToolResult{Text: string(b), Read: []module.ToolSource{{Name: string(k.kind), Link: done.Link}}}, err
}

// EditOf is an Edit of kind from edits as the contract and the tools
// spell them.
func EditOf(kind Kind, account, fileID string, edits jsontext.Value) (Edit, error) {
	e := Edit{Account: account, Kind: kind, FileID: fileID}
	var err error
	switch kind {
	case KindDocument:
		err = json.Unmarshal(edits, &e.Document)
	case KindSpreadsheet:
		err = json.Unmarshal(edits, &e.Sheet)
	case KindPresentation:
		err = json.Unmarshal(edits, &e.Slides)
	default:
		return Edit{}, google.Invalid("kind", "document, spreadsheet or presentation")
	}
	if err != nil {
		return Edit{}, google.Invalid("edits", "a list of edits of the file's kind")
	}
	return e, nil
}

// title is the file's title.
func (f File) title() string {
	switch {
	case f.Document != nil:
		return f.Document.Title
	case f.Spreadsheet != nil:
		return f.Spreadsheet.Title
	case f.Presentation != nil:
		return f.Presentation.Title
	}
	return string(f.Kind)
}

// Shown is f as the model and the API read it.
func Shown(f File) map[string]any {
	out := map[string]any{"account": f.Account, "kind": f.Kind, "link": f.Link, "title": f.title(), "cut": f.Cut}
	switch {
	case f.Document != nil:
		blocks := make([]map[string]any, len(f.Document.Blocks))
		for i, b := range f.Document.Blocks {
			blocks[i] = map[string]any{"start": b.Start, "end": b.End, "style": b.Style, "table": b.Table, "text": b.Text}
		}
		out["blocks"], out["end"] = blocks, f.Document.End
	case f.Spreadsheet != nil:
		sheets := make([]map[string]any, len(f.Spreadsheet.Sheets))
		for i, sh := range f.Spreadsheet.Sheets {
			sheets[i] = map[string]any{"id": sh.ID, "title": sh.Title, "rows": sh.Rows, "columns": sh.Columns}
		}
		ranges := make([]map[string]any, len(f.Spreadsheet.Ranges))
		for i, r := range f.Spreadsheet.Ranges {
			ranges[i] = map[string]any{"range": r.Range, "values": r.Values}
		}
		out["sheets"], out["ranges"] = sheets, ranges
	case f.Presentation != nil:
		slides := make([]map[string]any, len(f.Presentation.Slides))
		for i, sl := range f.Presentation.Slides {
			elements := make([]map[string]any, len(sl.Elements))
			for j, e := range sl.Elements {
				elements[j] = map[string]any{"id": e.ID, "kind": e.Kind, "text": e.Text}
			}
			slides[i] = map[string]any{"id": sl.ID, "elements": elements}
		}
		out["slides"] = slides
	}
	return out
}

// explained is err as the model may read it: a wrong input or edit, a
// file the person cannot open, or what they must do first; any other
// error stays the api's to log.
func explained(err error) error {
	for _, known := range []error{google.ErrInvalidInput, google.ErrConflict, google.ErrNotFound, google.ErrForbidden} {
		if errors.Is(err, known) {
			return &module.ToolProblem{Err: err}
		}
	}
	return err
}
