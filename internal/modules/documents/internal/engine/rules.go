// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"errors"
	"regexp"
	"slices"

	prosemirror "github.com/zweiundeins/prosemirror-go"
)

// maxAttr is the longest string an attribute holds: a link's address.
const maxAttr = 2048

// check holds a commit's result to the schema, the attributes' rules and
// the document's limits; only the blocks that changed are looked at.
func check(before, after prosemirror.Doc, l Limits) error {
	if depth(after) > MaxDepth && depth(after) > depth(before) {
		return refuse("blocks lie too deep in each other")
	}
	rules := prosemirror.Rules{MaxBytes: l.Bytes, MaxBlocks: l.Blocks, MaxAttrLength: maxAttr, Nodes: nodeRules, Marks: markRules}
	err := rules.Check(before, after)
	if _, ok := errors.AsType[*prosemirror.RuleError](err); ok {
		return refuse(err.Error())
	}
	if err != nil {
		return err
	}
	return checkLive(before, after, l.LiveBlock)
}

// depth is how many blocks lie in each other at most.
func depth(n *prosemirror.Node) int {
	deepest := 0
	for _, c := range n.Content().Nodes() {
		if c.IsBlock() {
			deepest = max(deepest, 1+depth(c))
		}
	}
	return deepest
}

var (
	language = regexp.MustCompile(`^[A-Za-z0-9+#._-]{1,40}$`)
	// mentioned is what a message's mention token holds (chat's mentions).
	mentioned = regexp.MustCompile(`^((group:)?[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}|channel|here)$`)
	callouts  = []any{"info", "success", "warning", "danger"}
)

type attrs interface{ Attr(name string) any }

// attribute refuses n when a value of its attributes is none it may have.
// Attributes without a rule here are of a kind the schema checks.
func attribute(n attrs, name string, allowed func(v any) bool) error {
	if allowed(n.Attr(name)) {
		return nil
	}
	return prosemirror.Refuse("A block has a value for %s the editor does not make.", name)
}

func oneOf(of ...any) func(any) bool {
	return func(v any) bool { return slices.Contains(of, v) }
}

func whole(from, to float64) func(any) bool {
	return func(v any) bool {
		f, ok := v.(float64)
		return ok && f == float64(int64(f)) && f >= from && f <= to
	}
}

func matching(re *regexp.Regexp) func(any) bool {
	return func(v any) bool {
		s, ok := v.(string)
		return ok && re.MatchString(s)
	}
}

func orNone(allowed func(any) bool) func(any) bool {
	return func(v any) bool { return v == nil || allowed(v) }
}

func widths(v any) bool {
	list, ok := v.([]any)
	return ok && len(list) <= 100 && !slices.ContainsFunc(list, func(w any) bool { return !whole(0, 10000)(w) })
}

var nodeRules = map[string]func(n, parent *prosemirror.Node) error{
	"heading":   func(n, _ *prosemirror.Node) error { return attribute(n, "level", whole(1, 3)) },
	"codeBlock": func(n, _ *prosemirror.Node) error { return attribute(n, "language", orNone(matching(language))) },
	"orderedList": func(n, _ *prosemirror.Node) error {
		if err := attribute(n, "start", whole(0, 1e9)); err != nil {
			return err
		}
		return attribute(n, "type", orNone(oneOf("1", "a", "A", "i", "I")))
	},
	"taskItem":    func(n, _ *prosemirror.Node) error { return attribute(n, "checked", oneOf(true, false)) },
	"callout":     func(n, _ *prosemirror.Node) error { return attribute(n, "kind", oneOf(callouts...)) },
	"mention":     func(n, _ *prosemirror.Node) error { return attribute(n, "id", matching(mentioned)) },
	"tableCell":   cell,
	"tableHeader": cell,
}

func cell(n, _ *prosemirror.Node) error {
	for _, err := range []error{
		attribute(n, "colspan", whole(1, 100)), attribute(n, "rowspan", whole(1, 1000)),
		attribute(n, "colwidth", orNone(widths)), attribute(n, "align", orNone(oneOf("left", "center", "right"))),
	} {
		if err != nil {
			return err
		}
	}
	return nil
}

var markRules = map[string]func(m *prosemirror.Mark, n *prosemirror.Node) error{
	// What the browser puts on the link itself stays the editor's: a class
	// or a target of someone's own could dress a link up as something else.
	"link": func(m *prosemirror.Mark, _ *prosemirror.Node) error {
		href, _ := m.Attr("href").(string)
		if _, ok := prosemirror.SafeHref(href); !ok {
			return prosemirror.Refuse("A link leads to an address that is not http, https or mailto.")
		}
		for name, allowed := range map[string]func(any) bool{
			"target": oneOf(nil, "_blank"), "rel": oneOf(nil, "noopener noreferrer nofollow"), "class": oneOf(nil), "title": oneOf(nil),
		} {
			if err := attribute(m, name, allowed); err != nil {
				return err
			}
		}
		return nil
	},
}
