// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package drive_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/drive"
)

// A person creates, renames, moves and rewrites files only through their
// own account that lets Aiyori change Drive, never one that only reads;
// each change is audited by the file's id and what changed, never its
// name or text.
func TestAPersonWritesTheirDriveThroughTheirOwnAccount(t *testing.T) {
	t.Parallel()
	s := newSetup(t)
	ada := google.Writer{PersonID: s.adaID}
	file := drive.NewFile{Name: " Minutes ", Kind: google.DriveDocument, Text: "Decided: 40 seats."}
	if _, err := s.part.CreateFile(t.Context(), ada, file); !errors.Is(err, drive.ErrNoWrite) {
		t.Fatalf("through no account that changes Drive: %v", err)
	}
	s.kept.Connect(google.Connection{
		UserID: s.adaID, Account: "ada@example.org", Access: []google.Access{google.AccessDriveWrite},
	}, "access-1")
	s.files.Opens["access-1"] = []string{"offer"}
	made, err := s.part.CreateFile(t.Context(), ada, file)
	if err != nil || made.Account != "ada@example.org" || made.File.Name != "Minutes" {
		t.Fatalf("%+v %v", made, err)
	}
	if e := s.audit.Last(t); e.Action != audit.DriveFileCreated || e.Details["file"] != made.File.ID || e.Details["kind"] != "document" {
		t.Errorf("audit %+v", e)
	}
	name := "Offer ACME v2"
	changed, err := s.part.UpdateFile(t.Context(), ada, drive.FileChange{
		FileID: "https://docs.google.com/document/d/offer/edit", Name: &name, ParentID: "folder1",
	})
	if err != nil || changed.File.Name != name || !slices.Equal(s.files.Moved, []string{"offer>folder1"}) {
		t.Fatalf("%+v %v %v", changed, err, s.files.Moved)
	}
	e := s.audit.Last(t)
	if e.Action != audit.DriveFileUpdated || e.Details["renamed"] != "true" || e.Details["moved"] != "true" || e.Details["content"] != "false" {
		t.Errorf("audit %+v", e)
	}
	for label, bad := range map[string]drive.FileChange{
		"nothing":       {FileID: "offer"},
		"a control":     {FileID: "offer", Name: new("a\nb")},
		"not an id":     {FileID: "../x", Name: &name},
		"a folder link": {FileID: "offer", ParentID: "a b"},
	} {
		if _, err := s.part.UpdateFile(t.Context(), ada, bad); !errors.Is(err, google.ErrInvalidInput) {
			t.Errorf("%s: %v", label, err)
		}
	}
	if _, err := s.part.UpdateFile(t.Context(), ada, drive.FileChange{FileID: "prices", Name: &name}); !errors.Is(err, google.ErrNotFound) {
		t.Errorf("a file the person cannot open: %v", err)
	}
	at := module.AssistantToolContext{PersonID: s.adaID}
	res, err := drive.NewTools(s.part).Call(t.Context(), at, drive.CreateTool, []byte(`{"name":"Plan","kind":"folder"}`))
	if err != nil || len(res.Read) != 1 || res.Read[0].Name != "Plan" {
		t.Errorf("the tool: %+v %v", res, err)
	}
}
