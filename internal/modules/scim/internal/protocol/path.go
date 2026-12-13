// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package protocol

import (
	"strconv"
	"strings"
)

// Path is an attribute path of a PATCH operation: attr, attr.sub,
// attr[filter] or attr[filter].sub. Extension is a path into a schema
// extension (Entra's enterprise attributes), which the service keeps
// none of.
type Path struct {
	Attr, Sub string
	Filter    *Filter
	Extension bool
}

// Filter is the one comparison the providers send, attr eq "value", in a
// list's filter and in a path's brackets.
type Filter struct {
	Attr, Value string
}

// ParsePath reads a PATCH path, the core schemas' URN prefix allowed.
func ParsePath(raw string) (Path, error) {
	p := strings.TrimSpace(raw)
	for _, schema := range []string{SchemaUser, SchemaGroup} {
		if len(p) > len(schema) && strings.EqualFold(p[:len(schema)+1], schema+":") {
			p = p[len(schema)+1:]
		}
	}
	if strings.HasPrefix(strings.ToLower(p), "urn:") {
		return Path{Attr: p, Extension: true}, nil
	}
	out, err := filtered(p)
	if err != nil {
		return Path{}, err
	}
	if !name(out.Attr) || out.Sub != "" && !name(out.Sub) {
		return Path{}, refuse(InvalidPath, "path: %q names no attribute", raw)
	}
	return out, nil
}

// filtered reads attr[filter] and attr[filter].sub, and else attr and
// attr.sub.
func filtered(p string) (Path, error) {
	open := strings.IndexByte(p, '[')
	if open < 0 {
		var out Path
		out.Attr, out.Sub, _ = strings.Cut(p, ".")
		return out, nil
	}
	end := strings.LastIndexByte(p, ']')
	if end < open {
		return Path{}, refuse(InvalidPath, "path: an unclosed filter")
	}
	f, err := ParseFilter(p[open+1 : end])
	if err != nil {
		return Path{}, refuse(InvalidPath, `path: a filter is attribute eq "value"`)
	}
	rest := p[end+1:]
	if rest != "" && !strings.HasPrefix(rest, ".") {
		return Path{}, refuse(InvalidPath, "path: text after the filter")
	}
	return Path{Attr: p[:open], Sub: strings.TrimPrefix(rest, "."), Filter: &f}, nil
}

// name reports whether s is an attribute name (RFC 7643, section 2.1).
func name(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		other := r >= '0' && r <= '9' || r == '_' || r == '-' || r == '$'
		if !letter && (i == 0 || !other) {
			return false
		}
	}
	return true
}

// ParseFilter reads attr eq "value"; another operator, a value that is
// no string, true, false or number, or text around it is refused.
func ParseFilter(raw string) (Filter, error) {
	attr, rest, _ := strings.Cut(strings.TrimSpace(raw), " ")
	op, value, _ := strings.Cut(strings.TrimSpace(rest), " ")
	value = strings.TrimSpace(value)
	if !name(attr) || !strings.EqualFold(op, "eq") || value == "" {
		return Filter{}, refuse(InvalidFilter, "filter: only attribute eq \"value\" is supported")
	}
	if strings.HasPrefix(value, `"`) {
		unquoted, err := strconv.Unquote(value)
		if err != nil {
			return Filter{}, refuse(InvalidFilter, "filter: an unclosed string")
		}
		return Filter{Attr: attr, Value: unquoted}, nil
	}
	if _, err := strconv.ParseFloat(value, 64); err != nil && value != "true" && value != "false" {
		return Filter{}, refuse(InvalidFilter, "filter: a value is a string, true, false or a number")
	}
	return Filter{Attr: attr, Value: value}, nil
}

// matches reports whether element is one the filter selects; attribute
// names and values compare without case, as the providers' are.
func (f Filter) matches(element any) bool {
	m, ok := element.(map[string]any)
	if !ok {
		return false
	}
	v, ok := get(m, f.Attr)
	return ok && strings.EqualFold(text(v), f.Value)
}

func text(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	return ""
}
