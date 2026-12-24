// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"cmp"
	"encoding/json/v2"
	"fmt"
	"net/url"
	"strings"

	prosemirror "github.com/zweiundeins/prosemirror-go"
)

const (
	// liveBlock is the block that shows a module's data: it holds the kind
	// and its parameters, nothing else.
	liveBlock = "liveBlock"
	// maxParams is how many bytes of JSON its parameters take at most.
	maxParams = 4 << 10
	// LiveBlockLink starts the address of a live block in Markdown: its
	// kind follows, and its parameters as the query.
	LiveBlockLink = "aiyori:live/"
)

// checkLive holds the live blocks a commit adds to l. One the
// document has already stays, also when its module is gone or takes other
// parameters by now: nobody could write around it otherwise.
func checkLive(before, after prosemirror.Doc, l Limits) error {
	added, counts := liveBlocks(after)
	if len(added) == 0 {
		return nil
	}
	had, hadCounts := liveBlocks(before)
	if err := checkCounts(hadCounts, counts, l); err != nil {
		return err
	}
	for key, n := range added {
		if _, ok := had[key]; ok {
			continue
		}
		if len(key) > maxParams {
			return refuse("a live block's parameters are too large")
		}
		if l.LiveBlock == nil {
			return refuse("live blocks are of no kind here")
		}
		if err := l.LiveBlock(n.AttrString("kind"), paramsOf(n)); err != nil {
			return refuse(err.Error())
		}
	}
	return nil
}

// checkCounts refuses live blocks past the bounds, unless the document held
// as many already.
func checkCounts(had, now map[string]int, l Limits) error {
	total := func(counts map[string]int) int {
		n := 0
		for _, c := range counts {
			n += c
		}
		return n
	}
	if n := total(now); l.LiveBlocks > 0 && n > l.LiveBlocks && n > total(had) {
		return refuse(fmt.Sprintf("a document holds at most %d live blocks", l.LiveBlocks))
	}
	for kind, n := range now {
		if l.MostLive == nil {
			break
		}
		if most := l.MostLive(kind); most > 0 && n > most && n > had[kind] {
			return refuse(fmt.Sprintf("a document holds at most %d live blocks %s", most, kind))
		}
	}
	return nil
}

// liveBlocks are the live blocks of doc, one of those that are the same,
// and how many of each kind there are.
func liveBlocks(doc prosemirror.Doc) (map[string]*node, map[string]int) {
	out, counts := map[string]*node{}, map[string]int{}
	doc.Descendants(func(n *node, _ int, _ *node, _ int) bool {
		if n.Type().Name() != liveBlock {
			return true
		}
		// What the parser read always writes again.
		params, _ := json.Marshal(paramsOf(n), json.Deterministic(true))
		kind := n.AttrString("kind")
		out[kind+" "+string(params)] = n
		counts[kind]++
		return true
	})
	return out, counts
}

// paramsOf are a live block's parameters; none for what is no object.
func paramsOf(n *node) map[string]any {
	params, _ := plainJSON(n.Attr("params")).(map[string]any)
	return params
}

// plainJSON is an attribute's value as encoding/json reads one.
func plainJSON(v any) any {
	switch v := v.(type) {
	case *prosemirror.Object:
		out := make(map[string]any, v.Len())
		for i := range v.Len() {
			key, value := v.Key(i)
			out[key] = plainJSON(value)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = plainJSON(v[i])
		}
		return out
	}
	return v
}

// liveLink writes a live block as a link named after the operation that
// answers its data, for who reads the Markdown to call.
func liveLink(w *writer, n *node) {
	kind := n.AttrString("kind")
	query := url.Values{}
	for name, v := range paramsOf(n) {
		list, ok := v.([]any)
		if !ok {
			list = []any{v}
		}
		for _, one := range list {
			query.Add(name, written(one))
		}
	}
	operation := ""
	if w.R != nil {
		operation = w.R(kind)
	}
	address := strings.TrimSuffix(LiveBlockLink+url.PathEscape(kind)+"?"+query.Encode(), "?")
	w.Line("[" + cmp.Or(operation, "live block") + "](<" + address + ">)")
}

// written is a parameter's value in a query.
func written(v any) string {
	switch v.(type) {
	case map[string]any, []any:
		raw, _ := json.Marshal(v, json.Deterministic(true))
		return string(raw)
	}
	return fmt.Sprint(v)
}
