// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets

import (
	"encoding/json/v2"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Column is a column of a data set.
type Column struct {
	Name string `json:"name"`
	Type Type   `json:"type"`
}

// Type is what a column's cells hold.
type Type string

// The column types.
const (
	TypeText   Type = "text"
	TypeNumber Type = "number"
	TypeTime   Type = "time"
)

// Cells are a row's values by column: a string for text and time (RFC
// 3339, in UTC), a float64 for a number. An empty cell is left out.
type Cells map[string]any

var columnName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// checkColumns checks a data set's columns and that key names one of them.
func checkColumns(columns []Column, key string) error {
	if len(columns) == 0 || len(columns) > MaxColumns {
		return fmt.Errorf("%w: columns: 1 to %d", ErrInvalidInput, MaxColumns)
	}
	seen := map[string]bool{}
	for _, c := range columns {
		if !columnName.MatchString(c.Name) {
			return fmt.Errorf("%w: columns: a name is 1 to 64 letters, digits, - and _", ErrInvalidInput)
		}
		if seen[c.Name] {
			return fmt.Errorf("%w: columns: two are named %s", ErrInvalidInput, c.Name)
		}
		if !slices.Contains([]Type{TypeText, TypeNumber, TypeTime}, c.Type) {
			return fmt.Errorf("%w: columns: the type of %s is text, number or time", ErrInvalidInput, c.Name)
		}
		seen[c.Name] = true
	}
	if key != "" && !seen[key] {
		return fmt.Errorf("%w: keyColumn: no column has this name", ErrInvalidInput)
	}
	return nil
}

// cellsOf reads a row's raw values by the columns' types. Values a caller
// sends must fit; an unknown column or an empty key is refused.
func (d DataSet) cellsOf(raw map[string]any) (Cells, error) {
	out := Cells{}
	for name, v := range raw {
		i := slices.IndexFunc(d.Columns, func(c Column) bool { return c.Name == name })
		if i < 0 {
			// The name is the caller's own: it may go back to them.
			return nil, fmt.Errorf("%w: the data set has no column %.64q", ErrInvalidInput, name)
		}
		cell, err := d.Columns[i].cell(v)
		if err != nil {
			return nil, err
		}
		if cell != nil {
			out[name] = cell
		}
	}
	if d.Key != "" && out[d.Key] == nil {
		return nil, fmt.Errorf("%w: the key column %s is empty", ErrInvalidInput, d.Key)
	}
	if len(d.keyOf(out)) > MaxKeyBytes {
		return nil, fmt.Errorf("%w: the key column %s takes at most %d bytes", ErrInvalidInput, d.Key, MaxKeyBytes)
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("%w: a cell holds no plain text", ErrInvalidInput)
	}
	if len(b) > MaxRowBytes {
		return nil, fmt.Errorf("%w: a row has at most %d bytes", ErrInvalidInput, MaxRowBytes)
	}
	return out, nil
}

// cell is v as c stores it, nil for an empty one. A workflow fills with
// texts alone, so a number and a time are read from their text too.
func (c Column) cell(v any) (any, error) {
	s, isText := v.(string)
	if v == nil || isText && strings.TrimSpace(s) == "" {
		return nil, nil
	}
	switch c.Type {
	case TypeNumber:
		if f, ok := numberOf(v); ok {
			return f, nil
		}
		return nil, fmt.Errorf("%w: column %s takes a number", ErrInvalidInput, c.Name)
	case TypeTime:
		if t, ok := timeOf(s); ok {
			return t.UTC().Format(time.RFC3339Nano), nil
		}
		return nil, fmt.Errorf("%w: column %s takes an RFC 3339 time or a date", ErrInvalidInput, c.Name)
	case TypeText:
	}
	if isText {
		// PostgreSQL's jsonb holds no NUL, and JSON only valid UTF-8.
		return strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "\uFFFD"), nil
	}
	b, err := json.Marshal(v, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("%w: column %s takes a text", ErrInvalidInput, c.Name)
	}
	return string(b), nil
}

func numberOf(v any) (float64, bool) {
	f, ok := v.(float64)
	if s, isText := v.(string); isText {
		var err error
		f, err = strconv.ParseFloat(strings.TrimSpace(s), 64)
		ok = err == nil
	}
	return f, ok && !math.IsNaN(f) && !math.IsInf(f, 0)
}

func timeOf(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339Nano, time.DateOnly} {
		t, err := time.Parse(layout, s)
		if err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// keyOf is the value that names a row of d, empty without a key column.
func (d DataSet) keyOf(c Cells) string {
	if d.Key == "" {
		return ""
	}
	if f, ok := c[d.Key].(float64); ok {
		return strconv.FormatFloat(f, 'g', -1, 64)
	}
	s, _ := c[d.Key].(string)
	return s
}
