// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// Edit is what a person edits in one of their files: in which account
// (their first that may edit documents when empty), which file of which
// kind, and the edits of that kind, applied in order.
type Edit struct {
	Account  string
	Kind     Kind
	FileID   string
	Document []google.DocumentEdit
	Sheet    []google.SheetEdit
	Slides   []google.SlideEdit
	// Formulas enters a spreadsheet's values as a person types them, so
	// a formula runs; without it every value is entered as it is.
	Formulas bool
}

// Edited is where an edit was made.
type Edited struct {
	Account string
	Link    string
	Edits   int
}

// maxCells bounds the cells one edit of a spreadsheet writes.
const maxCells = 10_000

// styles are the paragraph styles an edit sets.
var styles = []string{"NORMAL_TEXT", "TITLE", "SUBTITLE", "HEADING_1", "HEADING_2", "HEADING_3", "HEADING_4"}

// objectID is the form of a slide's or a shape's id.
var objectID = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,100}$`)

// Edit applies in's edits as the writer, audited by the file, its kind
// and the number of edits, never their text.
func (s *Service) Edit(ctx context.Context, w google.Writer, in Edit) (Edited, error) {
	in.FileID = google.DriveFileIDOf(in.FileID)
	if err := checkFile(in.Kind, in.FileID); err != nil {
		return Edited{}, err
	}
	n, err := in.check()
	if err != nil {
		return Edited{}, err
	}
	if err := s.CheckPerson(ctx, w); err != nil {
		return Edited{}, err
	}
	out := Edited{Link: links[in.Kind] + in.FileID + "/edit", Edits: n}
	err = s.with(ctx, w.PersonID, in.Account, func(d google.Documents, access, account string) error {
		out.Account = account
		switch in.Kind {
		case KindDocument:
			return d.EditDocument(ctx, access, in.FileID, in.Document)
		case KindSpreadsheet:
			return d.EditSpreadsheet(ctx, access, in.FileID, in.Sheet, in.Formulas)
		}
		p, err := d.Presentation(ctx, access, in.FileID)
		if err != nil {
			return err
		}
		edits, err := withText(p, in.Slides)
		if err != nil {
			return err
		}
		return d.EditPresentation(ctx, access, in.FileID, edits)
	})
	if err != nil {
		return Edited{}, err
	}
	s.RecordWrite(ctx, w, audit.DocumentEdited, "users/"+w.PersonID.String(), out.Account, map[string]string{
		"file": in.FileID, "kind": string(in.Kind), "edits": strconv.Itoa(n), "formulas": strconv.FormatBool(in.Formulas),
	})
	return out, nil
}

// check refuses edits that are not of the file's kind or not whole, and
// counts them.
func (in Edit) check() (int, error) {
	var n int
	var err error
	switch in.Kind {
	case KindDocument:
		n, err = len(in.Document), checkEach(in.Document, checkDocument)
	case KindSpreadsheet:
		n, err = len(in.Sheet), checkEach(in.Sheet, checkSheet)
	default:
		n, err = len(in.Slides), checkEach(in.Slides, checkSlide)
	}
	if err == nil && (n == 0 || n > google.MaxEdits) {
		err = google.Invalid("edits", fmt.Sprintf("1 to %d", google.MaxEdits))
	}
	return n, err
}

func checkEach[E any](edits []E, check func(E) error) error {
	for i, e := range edits {
		if err := check(e); err != nil {
			return fmt.Errorf("edit %d: %w", i+1, err)
		}
	}
	return nil
}

func checkDocument(e google.DocumentEdit) error {
	span := e.Start >= 1 && e.End > e.Start
	switch {
	case e.Op == google.EditInsert && e.Text != "" && e.Index >= 0:
	case e.Op == google.EditReplace && e.Find != "":
	case e.Op == google.EditDelete && span:
	case e.Op == google.EditStyle && span && slices.Contains(styles, e.Style):
	default:
		return google.Invalid("edits", "insert with text, replace with find, delete or style from start to an end after it")
	}
	if utf8.RuneCountInString(e.Text) > 100_000 || utf8.RuneCountInString(e.Find) > 1000 {
		return google.Invalid("text", "at most 100,000 characters, find at most 1,000")
	}
	return nil
}

func checkSheet(e google.SheetEdit) error {
	cells := 0
	for _, row := range e.Values {
		cells += len(row)
	}
	ranged := e.Range != "" && utf8.RuneCountInString(e.Range) <= 200
	switch {
	case (e.Op == google.EditSet || e.Op == google.EditAppend) && ranged && cells > 0 && cells <= maxCells:
	case e.Op == google.EditClear && ranged:
	case e.Op == google.EditAddSheet && e.Title != "" && utf8.RuneCountInString(e.Title) <= 100:
	default:
		return google.Invalid("edits", fmt.Sprintf("set or append values (1 to %d cells) in a range, clear a range, or addSheet with a title", maxCells))
	}
	return nil
}

func checkSlide(e google.SlideEdit) error {
	switch {
	case e.Op == google.EditReplace && e.Find != "":
	case (e.Op == google.EditSetText || e.Op == google.EditDelete) && objectID.MatchString(e.ObjectID):
	case e.Op == google.EditAddSlide:
	default:
		return google.Invalid("edits", "replace with find, setText or delete with an objectId from slides_read, or addSlide")
	}
	if utf8.RuneCountInString(e.Text) > 20_000 || utf8.RuneCountInString(e.Title) > 1000 {
		return google.Invalid("text", "at most 20,000 characters, title at most 1,000")
	}
	return nil
}

// withText marks the shapes that have text, which setText deletes first;
// an id the presentation does not hold is refused before anything
// changes.
func withText(p google.Presentation, edits []google.SlideEdit) ([]google.SlideEdit, error) {
	text := map[string]bool{}
	for _, sl := range p.Slides {
		text[sl.ID] = false
		for _, e := range sl.Elements {
			text[e.ID] = e.Text != ""
		}
	}
	out := slices.Clone(edits)
	for i, e := range out {
		if e.ObjectID == "" {
			continue
		}
		has, ok := text[e.ObjectID]
		if !ok {
			return nil, google.Invalid("objectId", "a slide's or shape's id from slides_read: "+e.ObjectID+" is none")
		}
		out[i].HasText = has
	}
	return out, nil
}
