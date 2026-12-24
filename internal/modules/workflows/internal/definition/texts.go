// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"encoding/json/v2"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Text is a string of a definition and its JSON pointer.
type Text struct{ Path, Text string }

// pointerKey escapes a member's name in a JSON pointer.
var pointerKey = strings.NewReplacer("~", "~0", "/", "~1")

// TextsOf are the strings of a definition, whatever its kinds, in the
// order of their pointers' members; none of one that is not JSON.
func TextsOf(raw []byte) []Text {
	var def any
	if err := json.Unmarshal(raw, &def); err != nil {
		return nil
	}
	return textsIn(nil, "", def)
}

func textsIn(out []Text, path string, v any) []Text {
	switch v := v.(type) {
	case string:
		out = append(out, Text{Path: path, Text: v})
	case []any:
		for i, item := range v {
			out = textsIn(out, path+"/"+strconv.Itoa(i), item)
		}
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			// A member's name is a text too: a header or a parameter is
			// written by whoever wrote its value.
			out = append(out, Text{Path: path + "/" + pointerKey.Replace(key), Text: key})
			out = textsIn(out, path+"/"+pointerKey.Replace(key), v[key])
		}
	}
	return out
}
