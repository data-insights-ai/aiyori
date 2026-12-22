// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"regexp"
	"strings"
)

// An open result is a value whose names come from outside: a webhook
// body's fields, a call's answer's. Each is a text under its prefix
// ({{trigger.body.ticket}}), never a target (docs/explanation/workflows.md, "Data fills text,
// never targets"). A kind names the prefix in Open; the values a scope
// holds keep it as "<prefix>*".

// openName is a name an open result takes: one field of the object's top
// level, as a JSON field is commonly named.
var openName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// TypeOf is the type of ref among values: a value of its own, or a name
// under one of their open prefixes, which is a text.
func TypeOf(values map[string]ValueType, ref string) (ValueType, bool) {
	if t, ok := values[ref]; ok {
		return t, true
	}
	for name := range values {
		prefix, open := strings.CutSuffix(name, "*")
		if rest, under := strings.CutPrefix(ref, prefix); open && under && openName.MatchString(rest) {
			return ValueText, true
		}
	}
	return "", false
}

// results are the values a kind gives under prefix, its open ones as
// "<prefix><open>*".
func results(prefix string, k Kind) map[string]ValueType {
	out := prefixed(prefix, k.Results)
	for _, o := range k.Open {
		out[prefix+o+"*"] = ValueText
	}
	return out
}

// storable is outside text as a run's data can hold it: valid UTF-8 (json
// refuses the rest) without NUL (jsonb refuses it), so a receiver's
// binary answer or a body with \u0000 cannot wedge the run.
func storable(s string) string {
	return strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "\uFFFD")
}

// OpenValues are the values a JSON object gives under prefix: the whole
// as prefix's own value, and each field of its top level whose name an
// open result takes as prefix.<name>, as text (a string as it is, any
// other value as its JSON). Anything but an object gives the whole alone.
func OpenValues(prefix string, raw []byte) map[string]string {
	out := map[string]string{prefix: storable(string(raw))}
	var fields map[string]jsontext.Value
	if json.Unmarshal(raw, &fields) != nil {
		return out
	}
	for name, v := range fields {
		if !openName.MatchString(name) {
			continue
		}
		var s string
		if json.Unmarshal(v, &s) == nil {
			out[prefix+"."+name] = storable(s)
			continue
		}
		_ = v.Compact() // valid, since the object parsed
		out[prefix+"."+name] = string(v)
	}
	return out
}
