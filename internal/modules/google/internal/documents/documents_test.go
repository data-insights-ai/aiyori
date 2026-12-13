// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/googletest"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/connections"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/documents"
)

// files are Google's files in memory for the token "access".
type files struct {
	doc   google.Document
	deck  google.Presentation
	edits []any
	// formulas are whether each spreadsheet edit entered formulas.
	formulas []bool
}

func (f *files) check(access string) error {
	if access != "access" {
		return google.ErrGrantRefused
	}
	return nil
}

func (f *files) Document(_ context.Context, access, id string) (google.Document, error) {
	if id != f.doc.ID {
		return google.Document{}, google.ErrNotFound
	}
	return f.doc, f.check(access)
}

func (f *files) EditDocument(_ context.Context, access, _ string, edits []google.DocumentEdit) error {
	f.edits = append(f.edits, edits)
	return f.check(access)
}

func (f *files) Spreadsheet(_ context.Context, access, id string, ranges []string) (google.Spreadsheet, error) {
	return google.Spreadsheet{ID: id, Ranges: []google.SheetRange{{Range: "A1:A3", Values: [][]string{{"a"}, {"b"}, {"c"}}}}}, f.check(access)
}

func (f *files) EditSpreadsheet(_ context.Context, access, _ string, edits []google.SheetEdit, formulas bool) error {
	f.edits = append(f.edits, edits)
	f.formulas = append(f.formulas, formulas)
	return f.check(access)
}

func (f *files) Presentation(_ context.Context, access, _ string) (google.Presentation, error) {
	return f.deck, f.check(access)
}

func (f *files) EditPresentation(_ context.Context, access, _ string, edits []google.SlideEdit) error {
	f.edits = append(f.edits, edits)
	return f.check(access)
}

type setup struct {
	part   *documents.Service
	files  *files
	kept   *googletest.Connections
	audit  *audittest.Recorder
	person uuid.UUID
	helper uuid.UUID
}

func newSetup(t *testing.T) *setup {
	t.Helper()
	s := &setup{files: &files{
		doc: google.Document{ID: "doc", Title: "Plan", End: 12, Blocks: []google.DocumentBlock{{Start: 1, End: 6, Style: "TITLE", Text: "Plan\n"}}},
		deck: google.Presentation{ID: "deck", Slides: []google.Slide{
			{ID: "s1", Elements: []google.SlideElement{{ID: "t1", Kind: "TITLE", Text: "Hi"}, {ID: "b1", Kind: "BODY"}}},
		}},
	}, kept: googletest.NewConnections(), audit: &audittest.Recorder{}, person: uuid.NewV7(), helper: uuid.NewV7()}
	core := google.NewService(google.Ports{
		Connections: s.kept, Audit: s.audit, Kinds: googletest.Kinds{s.helper: true}, Documents: s.files,
	})
	s.part = documents.NewService(core, connections.NewService(core))
	return s
}

func (s *setup) connect(access ...google.Access) {
	s.kept.Connect(google.Connection{UserID: s.person, Account: "ada@example.org", Access: access}, "access")
}

// A person's documents are read and edited only through their own
// account that lets Aiyori edit documents; edits of another kind or with
// an id the presentation does not hold change nothing, and an edit is
// audited by its count, never its text.
func TestDocumentsAreEditedThroughThePersonsOwnAccount(t *testing.T) {
	t.Parallel()
	s := newSetup(t)
	ada := google.Writer{PersonID: s.person}
	edit := documents.Edit{
		Kind: documents.KindDocument, FileID: "https://docs.google.com/document/d/doc/edit",
		Document: []google.DocumentEdit{{Op: google.EditInsert, Text: "secret plan"}},
	}
	if _, err := s.part.ReadOf(t.Context(), s.person, "", documents.KindDocument, "doc", nil); !errors.Is(err, documents.ErrNotConnected) {
		t.Fatalf("without the access: %v", err)
	}
	s.connect(google.AccessDrive)
	if _, err := s.part.Edit(t.Context(), ada, edit); !errors.Is(err, documents.ErrNotConnected) {
		t.Fatalf("with Drive alone: %v", err)
	}
	s.connect(google.AccessDocuments)
	f, err := s.part.ReadOf(t.Context(), s.person, "", documents.KindDocument, "doc", nil)
	if err != nil || f.Document.Title != "Plan" || f.Link != "https://docs.google.com/document/d/doc/edit" || f.Account != "ada@example.org" {
		t.Fatalf("%+v %v", f, err)
	}
	if _, err := s.part.Edit(t.Context(), google.Writer{PersonID: s.helper}, edit); !errors.Is(err, google.ErrNotAPerson) {
		t.Errorf("an assistant's account: %v", err)
	}
	done, err := s.part.Edit(t.Context(), ada, edit)
	if err != nil || done.Edits != 1 || len(s.files.edits) != 1 {
		t.Fatalf("%+v %v", done, err)
	}
	e := s.audit.Last(t)
	details := strings.Join(slices.Collect(maps.Values(e.Details)), " ")
	if e.Action != audit.DocumentEdited || e.Details["file"] != "doc" || e.Details["edits"] != "1" || strings.Contains(details, "secret") {
		t.Errorf("audit %+v", e)
	}
	for name, bad := range map[string]documents.Edit{
		"a sheet's edit":   {Kind: documents.KindDocument, FileID: "doc", Document: []google.DocumentEdit{{Op: google.EditAppend}}},
		"no edits":         {Kind: documents.KindDocument, FileID: "doc"},
		"a span backwards": {Kind: documents.KindDocument, FileID: "doc", Document: []google.DocumentEdit{{Op: google.EditDelete, Start: 5, End: 2}}},
		"an unknown shape": {Kind: documents.KindPresentation, FileID: "deck", Slides: []google.SlideEdit{{Op: google.EditSetText, ObjectID: "zz", Text: "x"}}},
	} {
		if _, err := s.part.Edit(t.Context(), ada, bad); !errors.Is(err, google.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(s.files.edits) != 1 {
		t.Errorf("a refused edit reached Google: %+v", s.files.edits)
	}
	if _, err := s.part.Edit(t.Context(), ada, documents.Edit{Kind: documents.KindPresentation, FileID: "deck", Slides: []google.SlideEdit{
		{Op: google.EditSetText, ObjectID: "t1", Text: "Hello"}, {Op: google.EditSetText, ObjectID: "b1", Text: "Body"},
	}}); err != nil {
		t.Fatal(err)
	}
	if sent := s.files.edits[1].([]google.SlideEdit); !sent[0].HasText || sent[1].HasText {
		t.Errorf("text marked %+v", sent)
	}
}

// The tools read a spreadsheet's cells and edit by the tool's kind; a
// spreadsheet's values go in as they are unless formulas are asked for.
func TestTheToolsReadAndEditByKind(t *testing.T) {
	t.Parallel()
	s := newSetup(t)
	s.connect(google.AccessDocuments)
	tools := documents.NewTools(s.part)
	at := module.AssistantToolContext{PersonID: s.person}
	res, err := tools.Call(t.Context(), at, google.ToolSheetsRead, []byte(`{"fileId":"sheet"}`))
	var out map[string]any
	if err != nil || json.Unmarshal([]byte(res.Text), &out) != nil || out["kind"] != "spreadsheet" || len(res.Read) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	_, err = tools.Call(t.Context(), at, google.ToolSheetsEdit, []byte(`{"fileId":"sheet","edits":[{"op":"set","range":"A1","values":[["1"]]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if sent := s.files.edits[0].([]google.SheetEdit); sent[0].Range != "A1" || sent[0].Values[0][0] != "1" {
		t.Errorf("sent %+v", sent)
	}
	formulas := []byte(`{"fileId":"sheet","formulas":true,"edits":[{"op":"set","range":"A2","values":[["=A1*2"]]}]}`)
	_, err = tools.Call(t.Context(), at, google.ToolSheetsEdit, formulas)
	if err != nil {
		t.Fatal(err)
	}
	// Values go in as they are, formulas only when the call asks for them.
	if got := s.files.formulas; len(got) != 2 || got[0] || !got[1] {
		t.Errorf("formulas %v", got)
	}
	if e := s.audit.Last(t); e.Details["formulas"] != "true" {
		t.Errorf("audit %+v", e)
	}
	_, err = tools.Call(t.Context(), at, google.ToolSheetsEdit, []byte(`{"fileId":"sheet","edits":[{"op":"insert","text":"x"}]}`))
	if _, ok := errors.AsType[*module.ToolProblem](err); !ok {
		t.Errorf("a document's edit of a sheet: %v", err)
	}
}
