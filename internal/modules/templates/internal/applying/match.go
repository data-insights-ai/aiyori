// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

// Which part of a template's new version is which part applied before, and
// the values the new version is rendered with.

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
)

// pairs are the applied parts by the part of d they are, in both by index:
// of its kind, the one of its key (definition.KeyOf) or, for what is left,
// the next in order. So a renamed workflow stays the workflow it was. A
// new document is never paired with a section of the channel's. A part of
// a definition applied once per channel is one group of applied parts.
func pairs(d definition.Definition, applied []AppliedPart) map[int][]int {
	groups := map[int][]int{} // by the index in the version applied
	for i, part := range applied {
		if !part.Obsolete {
			groups[part.Index] = append(groups[part.Index], i)
		}
	}
	out := map[int][]int{}
	take := func(at int, fits func(first AppliedPart) bool) {
		kind, _ := d.Parts[at]["kind"].(string)
		for _, index := range slices.Sorted(maps.Keys(groups)) {
			first := applied[groups[index][0]]
			if first.Kind != kind || kind == definition.KindDocument && first.Created != (d.Parts[at]["section"] == nil) || !fits(first) {
				continue
			}
			out[at] = groups[index]
			delete(groups, index)
			return
		}
	}
	for at, m := range d.Parts {
		if key := definition.KeyOf(m); key != "" {
			take(at, func(first AppliedPart) bool { return first.Key == key })
		}
	}
	for at := range d.Parts {
		if _, paired := out[at]; !paired {
			take(at, func(AppliedPart) bool { return true })
		}
	}
	return out
}

// placedIn takes from group the applied part that is in the place of st:
// the channel of a membership, a channel's workflow or a document, which
// none of them leaves. A workflow applied before its channel was kept is
// the next one that names none.
func placedIn(st step, applied []AppliedPart, group *[]int) *AppliedPart {
	place := placeOf(st.part)
	same := func(i int) bool {
		switch st.part.Kind {
		case definition.KindMembership:
			return applied[i].ID == place
		case definition.KindWorkflow, definition.KindDocument:
			return applied[i].ChannelID == place
		}
		return true
	}
	at := slices.IndexFunc(*group, same)
	if at < 0 && st.part.Kind == definition.KindWorkflow {
		at = slices.IndexFunc(*group, func(i int) bool { return applied[i].ChannelID == uuid.UUID{} })
	}
	if at < 0 {
		return nil
	}
	part := applied[(*group)[at]]
	*group = slices.Delete(slices.Clone(*group), at, at+1)
	return &part
}

// placeOf is the channel a rendered part is in; zero for one that is not
// there yet and for the applier's own workflow.
func placeOf(part definition.Part) uuid.UUID {
	if part.Kind == definition.KindWorkflow && scopeOf(part.Fields) != "channel" {
		return uuid.UUID{}
	}
	id, err := channelOf(part)
	if err != nil {
		return uuid.UUID{}
	}
	return id
}

// updateValues are the values d is rendered with: those it was applied
// with, as far as d has their parameters and they hold, and for the others
// given ones. A value given for one that holds is refused: an update
// brings the new version, and never moves what was applied. unsent are the
// addresses parameters without a value, whose guests nobody asks for: an
// applied template keeps no address.
func updateValues(d definition.Definition, stored, given map[string]any) (values map[string]any, unsent map[string]bool, err error) {
	given, stored = canonical(d, given), canonical(d, stored) // a row may hold another spelling
	values, unsent = maps.Clone(given), map[string]bool{}
	if values == nil {
		values = map[string]any{}
	}
	for _, p := range d.Parameters {
		was, applied := stored[p.Name]
		_, sent := given[p.Name]
		switch {
		case applied && definition.Holds(p, was):
			if sent && hashOf(given[p.Name]) != hashOf(was) {
				return nil, nil, fmt.Errorf("%w: values/%s: the applied template has this value already", templates.ErrInvalidInput, p.Name)
			}
			values[p.Name] = was
		case !sent && p.Type == definition.TypeAddresses:
			values[p.Name], unsent[p.Name] = p.Example, true
		}
	}
	return values, unsent, nil
}

// WithoutPerson are an applied row's values once a person's account is
// erased: their id is gone from a person and a people parameter, whose
// next update asks for another, and no text names them any more.
func WithoutPerson(values map[string]any, person uuid.UUID) map[string]any {
	spelled := spellings(person)
	out := map[string]any{}
	for name, v := range values {
		if v = without(v, person, spelled); v != nil {
			out[name] = v
		}
	}
	return out
}

// spellings matches id in a text, in either case and with or without its
// hyphens: rows written before ids were spelled one way may hold any.
func spellings(id uuid.UUID) *regexp.Regexp {
	return regexp.MustCompile("(?i)" + strings.ReplaceAll(id.String(), "-", "-?"))
}

// without is v without id: nil for v itself and for a list of nothing
// else. In a text the zero id takes its place.
func without(v any, id uuid.UUID, spelled *regexp.Regexp) any {
	switch x := v.(type) {
	case string:
		if named, err := uuid.Parse(x); err == nil && named == id {
			return nil
		}
		return spelled.ReplaceAllString(x, uuid.UUID{}.String())
	case []any:
		out := make([]any, 0, len(x))
		for _, item := range x {
			if item = without(item, id, spelled); item != nil {
				out = append(out, item)
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	}
	return v
}

// Unchanged reports whether now is still what was was when an update read
// it: a store replaces no other.
func Unchanged(was, now Applied) bool {
	return was.Version == now.Version && was.Claimed.Equal(now.Claimed) && hashOf(was.Values) == hashOf(now.Values) && hashOf(was.Parts) == hashOf(now.Parts)
}
