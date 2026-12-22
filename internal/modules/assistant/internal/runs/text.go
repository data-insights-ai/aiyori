// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"slices"
	"strings"
)

const replacement = "\uFFFD"

// Storable is s without what no text or JSON column takes: a NUL byte and
// bytes that are no UTF-8, each shown as the replacement character. What a
// model wrote (clients/llm) and a tool returned enters a run through it, as
// an answer that waits is stored with its rounds.
func Storable(s string) string {
	return strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", replacement), replacement)
}

// storableValue is a call's input, as decoded from JSON, with each of its
// texts and names storable.
func storableValue(v any) any {
	switch v := v.(type) {
	case string:
		return Storable(v)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = storableValue(item)
		}
		return out
	case map[string]any:
		return storableInput(v)
	}
	return v
}

// storableInput is a call's input with each text and name in it Storable.
func storableInput(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for name, v := range in {
		out[Storable(name)] = storableValue(v)
	}
	return out
}

// Storable is c with all it holds of the model's words Storable.
func (c ToolCall) Storable() ToolCall {
	c.ID, c.Name, c.Input = Storable(c.ID), Storable(c.Name), storableInput(c.Input)
	return c
}

// Storable is r with its texts Storable.
func (r ToolResult) Storable() ToolResult {
	r.Content, r.RunNote, r.Read = Storable(r.Content), Storable(r.RunNote), slices.Clone(r.Read)
	for i, s := range r.Read {
		r.Read[i].Name, r.Read[i].Link = Storable(s.Name), Storable(s.Link)
	}
	return r
}
