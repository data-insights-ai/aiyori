// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mattermost

import (
	"encoding/json/jsontext"
	"maps"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// reference is the page that says, for each field of Mattermost's bulk
// export, what the import does with it.
const reference = "../../../../../docs/reference/mattermost-import.md"

// A row of the page: | `path` | Status, ... |.
var (
	sectionRow = regexp.MustCompile("^### `([a-z_]+)`")
	fieldRow   = regexp.MustCompile("^\\| `([a-z_.\\[\\]]+)` \\| (Imported|Read|Not imported)\\b")
)

// The page and the decoder agree: every field the decoder reads is on the
// page as imported or read, and every field the page says is imported or
// read is decoded (or lies in a value the decoder keeps raw, such as a
// post's message attachments).
func TestTheReferenceNamesEveryFieldTheDecoderReads(t *testing.T) {
	page, err := os.ReadFile(reference)
	if err != nil {
		t.Fatal(err)
	}
	used, listed := map[string]bool{}, map[string]bool{}
	section := ""
	for line := range strings.Lines(string(page)) {
		if m := sectionRow.FindStringSubmatch(line); m != nil {
			section = m[1]
			continue
		}
		if m := fieldRow.FindStringSubmatch(line); m != nil && section != "" {
			listed[section+"."+m[1]] = true
			used[section+"."+m[1]] = m[2] != "Not imported"
		}
	}
	decoded, raw := decodedFields()
	for _, f := range slices.Sorted(maps.Keys(decoded)) {
		if !used[f] {
			t.Errorf("%s is decoded, but the page does not say it is imported or read", f)
		}
	}
	for f, u := range used {
		if u && !decoded[f] && !slices.ContainsFunc(raw, func(r string) bool { return strings.HasPrefix(f, r+".") || strings.HasPrefix(f, r+"[]") }) {
			t.Errorf("the page says %s is imported or read, but the decoder does not read it", f)
		}
	}
	if len(listed) < 100 {
		t.Errorf("the page lists only %d fields", len(listed))
	}
}

// decodedFields are the fields Decode reads, as section.path, and those
// it keeps as raw JSON. A post's replies are the section reply.
func decodedFields() (map[string]bool, []string) {
	out := map[string]bool{}
	var raw []string
	line := reflect.TypeFor[Line]()
	for f := range line.Fields() {
		name := jsonName(f)
		switch name {
		case "type":
			continue
		case "version":
			out["version.version"] = true
			continue
		}
		walk(f.Type.Elem(), name+".", out, &raw)
	}
	walk(reflect.TypeFor[Reply](), "reply.", out, &raw)
	return out, raw
}

var rawValue = reflect.TypeFor[jsontext.Value]()

func walk(t reflect.Type, prefix string, out map[string]bool, raw *[]string) {
	for f := range t.Fields() {
		if strings.Contains(f.Tag.Get("json"), "inline") {
			walk(f.Type, prefix, out, raw)
			continue
		}
		path := prefix + jsonName(f)
		ft := f.Type
		if ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		switch {
		case ft == rawValue:
			out[path] = true
			*raw = append(*raw, path)
		case ft.Kind() == reflect.Slice && ft.Elem() == reflect.TypeFor[Reply]():
			out[path] = true
		case ft.Kind() == reflect.Slice && ft.Elem().Kind() == reflect.Struct:
			walk(ft.Elem(), path+"[].", out, raw)
		case ft.Kind() == reflect.Struct:
			walk(ft, path+".", out, raw)
		default:
			out[path] = true
		}
	}
}

func jsonName(f reflect.StructField) string {
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	return name
}

// The paths the test prints help write the page.
func TestDecodedFieldsAreNamed(t *testing.T) {
	decoded, _ := decodedFields()
	if len(decoded) == 0 {
		t.Fatal("no fields")
	}
	if os.Getenv("PRINT_FIELDS") != "" {
		for _, f := range slices.Sorted(maps.Keys(decoded)) {
			t.Log(f)
		}
	}
}
