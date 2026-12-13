// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// sheetsAPI is a spreadsheet's path in the Sheets API.
func (c *Client) sheetsAPI(id string) string {
	return c.sheets + "/v4/spreadsheets/" + url.PathEscape(id)
}

// Spreadsheet implements google.Documents: the sheets' titles and
// sizes, and each range's values as shown.
func (c *Client) Spreadsheet(ctx context.Context, access, id string, ranges []string) (google.Spreadsheet, error) {
	var s struct {
		ID         string `json:"spreadsheetId"`
		Properties struct {
			Title string `json:"title"`
		} `json:"properties"`
		Sheets []struct {
			Properties struct {
				ID    int    `json:"sheetId"`
				Title string `json:"title"`
				Grid  struct {
					Rows    int `json:"rowCount"`
					Columns int `json:"columnCount"`
				} `json:"gridProperties"`
			} `json:"properties"`
		} `json:"sheets"`
	}
	q := url.Values{"fields": {"spreadsheetId,properties.title,sheets.properties(sheetId,title,gridProperties)"}}
	if err := c.get(ctx, access, c.sheetsAPI(id)+"?"+q.Encode(), &s); err != nil {
		return google.Spreadsheet{}, err
	}
	out := google.Spreadsheet{ID: s.ID, Title: s.Properties.Title}
	for _, sh := range s.Sheets {
		p := sh.Properties
		out.Sheets = append(out.Sheets, google.Sheet{ID: p.ID, Title: p.Title, Rows: p.Grid.Rows, Columns: p.Grid.Columns})
	}
	if len(ranges) == 0 && len(out.Sheets) > 0 {
		ranges = []string{quoteSheet(out.Sheets[0].Title)}
	}
	if len(ranges) == 0 {
		return out, nil
	}
	var v struct {
		Ranges []struct {
			Range  string  `json:"range"`
			Values [][]any `json:"values"`
		} `json:"valueRanges"`
	}
	vq := url.Values{"ranges": ranges, "valueRenderOption": {"FORMATTED_VALUE"}}
	if err := asInput(c.get(ctx, access, c.sheetsAPI(id)+"/values:batchGet?"+vq.Encode(), &v)); err != nil {
		return google.Spreadsheet{}, err
	}
	for _, r := range v.Ranges {
		rows := make([][]string, len(r.Values))
		for i, row := range r.Values {
			rows[i] = make([]string, len(row))
			for j, cell := range row {
				rows[i][j] = fmt.Sprint(cell)
			}
		}
		out.Ranges = append(out.Ranges, google.SheetRange{Range: r.Range, Values: rows})
	}
	return out, nil
}

// quoteSheet is a sheet's title as a range of A1 notation names it.
func quoteSheet(title string) string {
	return "'" + strings.ReplaceAll(title, "'", "''") + "'"
}

// EditSpreadsheet implements google.Documents: each edit one request,
// in order, values entered as they are (RAW), or as a person types them
// with formulas (USER_ENTERED). An edit that fails
// leaves those before it done, and its error names its number.
func (c *Client) EditSpreadsheet(ctx context.Context, access, id string, edits []google.SheetEdit, formulas bool) error {
	input := "RAW"
	if formulas {
		input = "USER_ENTERED"
	}
	for i, e := range edits {
		method, target, body := http.MethodPost, "", map[string]any{}
		entered := url.Values{"valueInputOption": {input}}
		switch e.Op {
		case google.EditSet:
			method, target, body = http.MethodPut, c.sheetsAPI(id)+"/values/"+url.PathEscape(e.Range)+"?"+entered.Encode(), map[string]any{"values": e.Values}
		case google.EditAppend:
			entered.Set("insertDataOption", "INSERT_ROWS")
			target, body = c.sheetsAPI(id)+"/values/"+url.PathEscape(e.Range)+":append?"+entered.Encode(), map[string]any{"values": e.Values}
		case google.EditClear:
			target = c.sheetsAPI(id) + "/values/" + url.PathEscape(e.Range) + ":clear"
		case google.EditAddSheet:
			target, body = c.sheetsAPI(id)+":batchUpdate", map[string]any{"requests": []any{
				map[string]any{"addSheet": map[string]any{"properties": map[string]any{"title": e.Title}}},
			}}
		default:
			return google.Invalid("op", "set, append, clear or addSheet")
		}
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		if err := c.change(ctx, method, access, target, b, nil); err != nil {
			return fmt.Errorf("edit %d of %d (those before it are done): %w", i+1, len(edits), err)
		}
	}
	return nil
}
