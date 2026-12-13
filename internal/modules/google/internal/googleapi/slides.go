// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"net/http"
	"net/url"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// slideText is a shape's or a cell's text.
type slideText struct {
	Text struct {
		Elements []struct {
			TextRun struct {
				Content string `json:"content"`
			} `json:"textRun"`
		} `json:"textElements"`
	} `json:"text"`
}

func (t slideText) String() string {
	var b strings.Builder
	for _, e := range t.Text.Elements {
		b.WriteString(e.TextRun.Content)
	}
	return b.String()
}

// pageElement is an element on a slide, the parts Aiyori reads.
type pageElement struct {
	ID    string `json:"objectId"`
	Shape *struct {
		slideText
		Type        string `json:"shapeType"`
		Placeholder struct {
			Type string `json:"type"`
		} `json:"placeholder"`
	} `json:"shape"`
	Table *struct {
		Rows []struct {
			Cells []slideText `json:"tableCells"`
		} `json:"tableRows"`
	} `json:"table"`
	Image *struct{} `json:"image"`
	Group *struct {
		Children []pageElement `json:"children"`
	} `json:"elementGroup"`
}

// elements are e as a slide's elements: a group's children in its place.
func (e pageElement) elements() []google.SlideElement {
	switch {
	case e.Shape != nil:
		kind := e.Shape.Type
		if e.Shape.Placeholder.Type != "" {
			kind = e.Shape.Placeholder.Type
		}
		return []google.SlideElement{{ID: e.ID, Kind: kind, Text: e.Shape.String()}}
	case e.Table != nil:
		var rows []string
		for _, r := range e.Table.Rows {
			var cells []string
			for _, c := range r.Cells {
				cells = append(cells, strings.TrimRight(c.String(), "\n"))
			}
			rows = append(rows, strings.Join(cells, "\t"))
		}
		return []google.SlideElement{{ID: e.ID, Kind: "TABLE", Text: strings.Join(rows, "\n")}}
	case e.Image != nil:
		return []google.SlideElement{{ID: e.ID, Kind: "IMAGE"}}
	case e.Group != nil:
		var out []google.SlideElement
		for _, child := range e.Group.Children {
			out = append(out, child.elements()...)
		}
		return out
	}
	return nil
}

// slidesAPI is a presentation's path in the Slides API.
func (c *Client) slidesAPI(id string) string {
	return c.slides + "/v1/presentations/" + url.PathEscape(id)
}

// Presentation implements google.Documents.
func (c *Client) Presentation(ctx context.Context, access, id string) (google.Presentation, error) {
	var p struct {
		ID     string `json:"presentationId"`
		Title  string `json:"title"`
		Slides []struct {
			ID       string        `json:"objectId"`
			Elements []pageElement `json:"pageElements"`
		} `json:"slides"`
	}
	if err := c.get(ctx, access, c.slidesAPI(id), &p); err != nil {
		return google.Presentation{}, err
	}
	out := google.Presentation{ID: p.ID, Title: p.Title}
	for _, s := range p.Slides {
		slide := google.Slide{ID: s.ID}
		for _, e := range s.Elements {
			slide.Elements = append(slide.Elements, e.elements()...)
		}
		out.Slides = append(out.Slides, slide)
	}
	return out, nil
}

// EditPresentation implements google.Documents: one batchUpdate, which
// Google applies whole or not at all.
func (c *Client) EditPresentation(ctx context.Context, access, id string, edits []google.SlideEdit) error {
	var requests []map[string]any
	insert := func(objectID, text string) {
		if text != "" {
			requests = append(requests, map[string]any{"insertText": map[string]any{"objectId": objectID, "insertionIndex": 0, "text": text}})
		}
	}
	for _, e := range edits {
		switch e.Op {
		case google.EditReplace:
			requests = append(requests, map[string]any{"replaceAllText": map[string]any{
				"containsText": map[string]any{"text": e.Find, "matchCase": e.MatchCase}, "replaceText": e.Text,
			}})
		case google.EditSetText:
			if e.HasText {
				requests = append(requests, map[string]any{"deleteText": map[string]any{"objectId": e.ObjectID, "textRange": map[string]any{"type": "ALL"}}})
			}
			insert(e.ObjectID, e.Text)
		case google.EditDelete:
			requests = append(requests, map[string]any{"deleteObject": map[string]any{"objectId": e.ObjectID}})
		case google.EditAddSlide:
			slide, title, body := objectID(), objectID(), objectID()
			requests = append(requests, map[string]any{"createSlide": map[string]any{
				"objectId":             slide,
				"slideLayoutReference": map[string]any{"predefinedLayout": "TITLE_AND_BODY"},
				"placeholderIdMappings": []any{
					map[string]any{"layoutPlaceholder": map[string]any{"type": "TITLE"}, "objectId": title},
					map[string]any{"layoutPlaceholder": map[string]any{"type": "BODY"}, "objectId": body},
				},
			}})
			insert(title, e.Title)
			insert(body, e.Text)
		default:
			return google.Invalid("op", "replace, setText, delete or addSlide")
		}
	}
	b, err := json.Marshal(map[string]any{"requests": requests})
	if err != nil {
		return err
	}
	return c.change(ctx, http.MethodPost, access, c.slidesAPI(id)+":batchUpdate", b, nil)
}

// objectID is a new object's id in Slides' form: 5 to 50 letters, digits
// and underscores, never one Google made.
func objectID() string { return "aiyori_" + strings.ToLower(rand.Text()) }
