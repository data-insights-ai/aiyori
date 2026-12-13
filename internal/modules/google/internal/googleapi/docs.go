// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/url"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// The scopes of editing Google's files (AccessDocuments): each reads and
// edits every file of its kind the person may edit, which Docs, Sheets
// and Slides need for the files a person already has.
const (
	ScopeDocuments     = "https://www.googleapis.com/auth/documents"
	ScopeSpreadsheets  = "https://www.googleapis.com/auth/spreadsheets"
	ScopePresentations = "https://www.googleapis.com/auth/presentations"
)

// docText is a run of text in Google's structure.
type docText struct {
	Elements []struct {
		TextRun struct {
			Content string `json:"content"`
		} `json:"textRun"`
	} `json:"elements"`
}

// docElement is a structural element of a document's body.
type docElement struct {
	Start     int `json:"startIndex"`
	End       int `json:"endIndex"`
	Paragraph *struct {
		docText
		Style struct {
			Named string `json:"namedStyleType"`
		} `json:"paragraphStyle"`
	} `json:"paragraph"`
	Table *struct {
		Rows []struct {
			Cells []struct {
				Content []docElement `json:"content"`
			} `json:"tableCells"`
		} `json:"tableRows"`
	} `json:"table"`
}

// text is the element's text: a paragraph's, or a table's cell by cell,
// separated by tabs and rows by newlines.
func (e docElement) text() string {
	switch {
	case e.Paragraph != nil:
		var b strings.Builder
		for _, r := range e.Paragraph.Elements {
			b.WriteString(r.TextRun.Content)
		}
		return b.String()
	case e.Table != nil:
		var rows []string
		for _, r := range e.Table.Rows {
			var cells []string
			for _, c := range r.Cells {
				var b strings.Builder
				for _, inner := range c.Content {
					b.WriteString(strings.TrimRight(inner.text(), "\n"))
				}
				cells = append(cells, b.String())
			}
			rows = append(rows, strings.Join(cells, "\t"))
		}
		return strings.Join(rows, "\n")
	}
	return ""
}

// Document implements google.Documents.
func (c *Client) Document(ctx context.Context, access, id string) (google.Document, error) {
	var d struct {
		ID    string `json:"documentId"`
		Title string `json:"title"`
		Body  struct {
			Content []docElement `json:"content"`
		} `json:"body"`
	}
	if err := c.get(ctx, access, c.docs+"/v1/documents/"+url.PathEscape(id), &d); err != nil {
		return google.Document{}, err
	}
	out := google.Document{ID: d.ID, Title: d.Title}
	for _, e := range d.Body.Content {
		out.End = max(out.End, e.End)
		switch {
		case e.Paragraph != nil:
			out.Blocks = append(out.Blocks, google.DocumentBlock{Start: e.Start, End: e.End, Style: e.Paragraph.Style.Named, Text: e.text()})
		case e.Table != nil:
			out.Blocks = append(out.Blocks, google.DocumentBlock{Start: e.Start, End: e.End, Table: true, Text: e.text()})
		}
	}
	return out, nil
}

// EditDocument implements google.Documents: one batchUpdate, which
// Google applies whole or not at all.
func (c *Client) EditDocument(ctx context.Context, access, id string, edits []google.DocumentEdit) error {
	requests := make([]map[string]any, 0, len(edits))
	for _, e := range edits {
		span := map[string]any{"startIndex": e.Start, "endIndex": e.End}
		switch e.Op {
		case google.EditInsert:
			at := map[string]any{"endOfSegmentLocation": map[string]any{}}
			if e.Index > 0 {
				at = map[string]any{"location": map[string]any{"index": e.Index}}
			}
			at["text"] = e.Text
			requests = append(requests, map[string]any{"insertText": at})
		case google.EditReplace:
			requests = append(requests, map[string]any{"replaceAllText": map[string]any{
				"containsText": map[string]any{"text": e.Find, "matchCase": e.MatchCase}, "replaceText": e.Text,
			}})
		case google.EditDelete:
			requests = append(requests, map[string]any{"deleteContentRange": map[string]any{"range": span}})
		case google.EditStyle:
			requests = append(requests, map[string]any{"updateParagraphStyle": map[string]any{
				"range": span, "paragraphStyle": map[string]any{"namedStyleType": e.Style}, "fields": "namedStyleType",
			}})
		default:
			return google.Invalid("op", "insert, replace, delete or style")
		}
	}
	body, err := json.Marshal(map[string]any{"requests": requests})
	if err != nil {
		return err
	}
	return c.change(ctx, http.MethodPost, access, c.docs+"/v1/documents/"+url.PathEscape(id)+":batchUpdate", body, nil)
}

var _ google.Documents = (*Client)(nil)
