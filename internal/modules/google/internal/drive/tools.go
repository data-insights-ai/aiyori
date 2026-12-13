// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package drive

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// The tools' names (google.AssistantToolSpecs).
const (
	SearchTool = google.ToolDriveSearch
	ReadTool   = google.ToolDriveRead
	CreateTool = google.ToolDriveCreate
	UpdateTool = google.ToolDriveUpdate
)

// toolResults bounds a search the model reads.
const toolResults = 10

// Tools are Drive's tools, which the connectors module offers a run of a
// person who connected Drive (Google, a built-in connector there) and the
// module's provider calls.
type Tools struct{ s *Service }

// NewTools offers Drive through s.
func NewTools(s *Service) Tools { return Tools{s} }

type toolIn struct {
	Query   string `json:"query"`
	FileID  string `json:"fileId"`
	Account string `json:"account"`
}

// shownFile is a file as the model reads it.
type shownFile struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Type     string    `json:"type"`
	Owner    string    `json:"owner,omitempty"`
	Modified time.Time `json:"modified"`
	Link     string    `json:"link"`
	Text     string    `json:"text,omitempty"`
	Cut      bool      `json:"cut,omitempty"`
	Account  string    `json:"account,omitempty"`
}

func shown(f google.DriveFile) shownFile {
	return shownFile{ID: f.ID, Name: f.Name, Type: f.MimeType, Owner: f.Owner, Modified: f.Modified, Link: f.Link}
}

// Call calls one of the tools: it acts for the run's person whatever the
// input names, in the account it names of theirs (their first with Drive
// when it names none), and the result names that account;
// module.ErrUnknownTool for another tool.
func (t Tools) Call(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value) (module.ToolResult, error) {
	switch name {
	case CreateTool, UpdateTool:
		return t.write(ctx, at, name, input)
	case SearchTool, ReadTool:
	default:
		return module.ToolResult{}, module.ErrUnknownTool
	}
	var in toolIn
	if err := json.Unmarshal(input, &in); err != nil {
		return module.ToolResult{}, explained(google.Invalid("input", "query or fileId"))
	}
	if name == SearchTool {
		return t.search(ctx, at, in.Account, in.Query)
	}
	return t.read(ctx, at, in.Account, in.FileID)
}

// search finds the person's files.
func (t Tools) search(ctx context.Context, at module.AssistantToolContext, account, query string) (module.ToolResult, error) {
	found, err := t.s.SearchOf(ctx, at.PersonID, account, query, toolResults)
	if err != nil {
		return module.ToolResult{}, explained(err)
	}
	list := make([]shownFile, len(found.Files))
	for i, f := range found.Files {
		list[i] = shown(f)
	}
	b, err := json.Marshal(map[string]any{"account": found.Account, "files": list})
	return module.ToolResult{Text: string(b)}, err
}

// read reads one of the person's files.
func (t Tools) read(ctx context.Context, at module.AssistantToolContext, account, file string) (module.ToolResult, error) {
	id := google.DriveFileIDOf(file)
	f, err := t.s.ReadOf(ctx, at.PersonID, account, id)
	if err != nil {
		return module.ToolResult{}, explained(err)
	}
	s := shown(f.DriveFile)
	s.Text, s.Cut, s.Account = f.Text, f.Cut, f.Account
	b, err := json.Marshal(s)
	return module.ToolResult{Text: string(b), Read: []module.ToolSource{{Name: f.Name, Link: f.Link}}}, err
}

// explained is err as the model may read it: a wrong input, a file the
// person cannot open or one too large, or what they or an admin must do
// first; any other error stays the api's to log.
func explained(err error) error {
	for _, known := range []error{google.ErrInvalidInput, google.ErrConflict, google.ErrNotFound, google.ErrTooLarge, google.ErrForbidden} {
		if errors.Is(err, known) {
			return &module.ToolProblem{Err: err}
		}
	}
	return err
}

// writeIn is a writing tool's input.
type writeIn struct {
	Account  string  `json:"account"`
	FileID   string  `json:"fileId"`
	Name     *string `json:"name"`
	Kind     string  `json:"kind"`
	Text     *string `json:"text"`
	ParentID string  `json:"parentId"`
	Formulas bool    `json:"formulas"`
}

// write creates or changes a file for the run's person, who confirmed
// the call (the assistant module asks them first).
func (t Tools) write(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value) (module.ToolResult, error) {
	var in writeIn
	if err := json.Unmarshal(input, &in); err != nil {
		return module.ToolResult{}, explained(google.Invalid("input", "the file's fields as the schema names them"))
	}
	var out Written
	var err error
	if name == CreateTool {
		f := google.NewDriveFile{Kind: google.DriveKind(in.Kind), ParentID: in.ParentID, Formulas: in.Formulas}
		if in.Name != nil {
			f.Name = *in.Name
		}
		if in.Text != nil {
			f.Text = *in.Text
		}
		out, err = t.s.CreateFile(ctx, google.ToolWriter(at), NewFile{Account: in.Account, NewDriveFile: f})
	} else {
		out, err = t.s.UpdateFile(ctx, google.ToolWriter(at), FileChange{
			Account: in.Account, FileID: in.FileID, Name: in.Name, ParentID: in.ParentID, Text: in.Text,
		})
	}
	if err != nil {
		return module.ToolResult{}, explained(err)
	}
	s := shown(out.File)
	s.Account = out.Account
	b, err := json.Marshal(s)
	return module.ToolResult{Text: string(b), Read: []module.ToolSource{{Name: out.File.Name, Link: out.File.Link}}}, err
}
