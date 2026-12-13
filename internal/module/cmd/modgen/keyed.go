// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// keptBody is the largest body rho-kit's middleware fingerprints (1 MiB);
// a larger one with a key is refused, so an operation that takes more
// takes no key.
const keptBody = 1 << 20

// keyed reports whether an operation takes an Idempotency-Key: a POST,
// as an agent retrying it would otherwise do it twice, whose kept answer
// can hold neither a secret nor content that outlives its deletion. Its
// answer is kept 24 hours and replayed as it was, so a POST is keyed when
// x-idempotent names the message its answer is about (a change of the
// message replaces the kept answer, internal/app/idempotency), or when
// every success answer is content-free (contentFree: ids, flags, counts,
// times and enum values; no text, link, code or URL). Left out besides:
// x-idempotent: false, one only a browser session reaches (x-api-key:
// false: it creates or restores access), one without a caller (security:
// [], no one to scope a key to), and one whose body rho-kit cannot
// fingerprint: not JSON (an upload, a form), streamed, or larger than
// keptBody.
func (c *contract) keyed(method string, op *yaml.Node) bool {
	if method != "post" || !fingerprinted(op) {
		return false
	}
	if v := value(op, "x-idempotent"); v != nil && v.Value == "false" {
		return false
	}
	if about(op) != "" || readOf(op) != "" {
		return true
	}
	for status, answer := range pairs(value(op, "responses")) {
		if !strings.HasPrefix(status, "2") {
			continue
		}
		if value(c.resolve(answer), "headers") != nil {
			return false // a header may carry what the body does not
		}
		for _, media := range pairs(value(c.resolve(answer), "content")) {
			if !c.contentFree(value(media, "schema"), map[*yaml.Node]bool{}) {
				return false
			}
		}
	}
	return true
}

// fingerprinted reports whether a request to op has a caller to scope a
// key to and a body rho-kit can fingerprint.
func fingerprinted(op *yaml.Node) bool {
	if v := value(op, "x-api-key"); v != nil && v.Value == "false" {
		return false
	}
	if s := value(op, "security"); s != nil && len(s.Content) == 0 {
		return false
	}
	if value(op, "x-stream") != nil {
		return false
	}
	if limit := value(op, "x-body-limit"); limit != nil {
		if n, err := strconv.ParseInt(limit.Value, 10, 64); err != nil || n > keptBody {
			return false
		}
	}
	for media := range pairs(value(value(op, "requestBody"), "content")) {
		if media != "application/json" {
			return false
		}
	}
	return true
}

// contentFree reports whether every value a schema allows is free of
// content and secrets: a flag, a number, a uuid, a time or a value of an
// enum, at any depth. It fails closed: free text, a schema it cannot read
// and one that allows any value hold content.
func (c *contract) contentFree(schema *yaml.Node, seen map[*yaml.Node]bool) bool {
	schema = c.resolve(schema)
	if schema == nil {
		return false
	}
	if seen[schema] {
		return true // a cycle: its other paths decide
	}
	seen[schema] = true
	if !known(schema) {
		return false
	}
	if value(schema, "enum") != nil || value(schema, "const") != nil {
		return true
	}
	if extra := value(schema, "additionalProperties"); extra != nil && extra.Value != "false" {
		return false
	}
	var parts []*yaml.Node
	for _, key := range composed {
		if subs := value(schema, key); subs != nil {
			parts = append(parts, subs.Content...)
		}
	}
	for _, p := range pairs(value(schema, "properties")) {
		parts = append(parts, p)
	}
	types := typesOf(schema)
	if slices.ContainsFunc(types, func(t string) bool { return !c.leafFree(schema, t, seen) }) {
		return false
	}
	if len(types) == 0 && len(parts) == 0 {
		return false // only a composition or properties say what it holds
	}
	return !slices.ContainsFunc(parts, func(p *yaml.Node) bool { return !c.contentFree(p, seen) })
}

// schemaKeywords are the keywords contentFree knows the meaning of; a
// schema with any other (not, patternProperties, if, an extension, …)
// may allow what it does not see.
var schemaKeywords = []string{
	"type", "format", "enum", "const", "properties", "required", "items", "additionalProperties",
	"allOf", "oneOf", "anyOf", "$ref", "discriminator",
	"description", "title", "example", "examples", "default", "deprecated", "readOnly", "writeOnly", "nullable",
	"minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "multipleOf",
	"minItems", "maxItems", "uniqueItems", "minLength", "maxLength", "pattern", "minProperties", "maxProperties",
}

// known reports whether contentFree knows every keyword of schema.
func known(schema *yaml.Node) bool {
	for key := range pairs(schema) {
		if !slices.Contains(schemaKeywords, key) {
			return false
		}
	}
	return true
}

// composed are the keys that compose a schema of others.
var composed = []string{"allOf", "oneOf", "anyOf"}

// typesOf are the types a schema names, one or a list.
func typesOf(schema *yaml.Node) []string {
	types := value(schema, "type")
	if types == nil {
		return nil
	}
	if types.Kind != yaml.SequenceNode {
		return []string{types.Value}
	}
	var out []string
	for _, t := range types.Content {
		out = append(out, t.Value)
	}
	return out
}

// leafFree reports whether a value of type t the schema allows holds no
// content.
func (c *contract) leafFree(schema *yaml.Node, t string, seen map[*yaml.Node]bool) bool {
	switch t {
	case "boolean", "integer", "number", "null":
		return true
	case "object":
		// Without its properties an object may hold anything.
		return value(schema, "properties") != nil || value(schema, "allOf") != nil
	case "array":
		return c.contentFree(value(schema, "items"), seen)
	case "string":
		f := value(schema, "format")
		return f != nil && slices.Contains(freeFormats, f.Value)
	}
	return false
}

// freeFormats are the string formats that hold no content.
var freeFormats = []string{"uuid", "date-time", "date", "duration"}

// resolve follows a node's $ref within the bundle's components.
func (c *contract) resolve(n *yaml.Node) *yaml.Node {
	for range 8 {
		ref := value(n, "$ref")
		if ref == nil {
			return n
		}
		kind, name, ok := strings.Cut(strings.TrimPrefix(ref.Value, "#/components/"), "/")
		if !ok {
			return nil
		}
		n = value(value(value(c.doc, "components"), kind), name)
	}
	return nil
}

// about is the field x-idempotent names: the message the operation's
// answer is about; "" for none.
func about(op *yaml.Node) string {
	v := value(op, "x-idempotent")
	if v == nil || v.Value == "true" || v.Value == "false" || strings.HasPrefix(v.Value, readPrefix) {
		return ""
	}
	return v.Value
}

// readPrefix opens x-idempotent of a create whose answer holds content:
// "get <operationId>" names the GET that reads what it created, so a key
// keeps only the created id and a replay reads it again as the caller
// (internal/app/idempotency).
const readPrefix = "get "

// readOf is the operationId x-idempotent names as the read of what the
// operation creates; "" for none.
func readOf(op *yaml.Node) string {
	v := value(op, "x-idempotent")
	if v == nil {
		return ""
	}
	id, ok := strings.CutPrefix(v.Value, readPrefix)
	if !ok {
		return ""
	}
	return id
}

// checkRead requires the read x-idempotent names to be a GET of one path
// parameter, the created id, that answers the schema the operation's
// success answers: a replay answers what the first request would have.
// The read takes no x-also-scopes: the replay checks a key's scope for it
// as the middleware does (Scopes.Permits), which a service's own extra
// scope check would contradict, turning a 403 created-unreadable into a
// 410 created-gone.
func (c *contract) checkRead(op *yaml.Node) error {
	read := readOf(op)
	if read == "" {
		return nil
	}
	id := value(op, "operationId").Value
	for path, item := range pairs(value(c.doc, "paths")) {
		get := value(item, "get")
		if get == nil || value(get, "operationId") == nil || value(get, "operationId").Value != read {
			continue
		}
		if value(get, "x-also-scopes") != nil {
			return fmt.Errorf("%s: x-idempotent reads with %s, which takes x-also-scopes", id, read)
		}
		if strings.Count(path, "{") != 1 {
			return fmt.Errorf("%s: x-idempotent reads with %s, whose path takes more than the created id", id, read)
		}
		if want, got := c.successSchema(op), c.successSchema(get); want == "" || want != got {
			return fmt.Errorf("%s: x-idempotent reads with %s, which answers %q, not %q", id, read, got, want)
		}
		return nil
	}
	return fmt.Errorf("%s: x-idempotent reads with %s, which is no GET of the contract", id, read)
}

// successSchema is the schema reference of op's first success answer.
func (c *contract) successSchema(op *yaml.Node) string {
	responses := value(op, "responses")
	var statuses []string
	for status := range pairs(responses) {
		statuses = append(statuses, status)
	}
	slices.Sort(statuses)
	for _, status := range statuses {
		if !strings.HasPrefix(status, "2") {
			continue
		}
		for _, media := range pairs(value(c.resolve(value(responses, status)), "content")) {
			if ref := value(value(media, "schema"), "$ref"); ref != nil {
				return ref.Value
			}
		}
	}
	return ""
}

// addIdempotencyKey adds the Idempotency-Key and its answers to a keyed
// operation. The answer to a request with a key is stored for 24 hours, so
// a keyed answer holds no secret (internal/api
// TestNoKeptAnswerHoldsASecret); a fragment does not name the key itself.
// An operation that states a 409 or 422 of its own keeps it: the problem
// type tells the key's from the operation's.
func addIdempotencyKey(op *yaml.Node, keyed bool) error {
	var id string
	if v := value(op, "operationId"); v != nil {
		id = v.Value
	}
	if about(op) != "" && !keyed {
		return fmt.Errorf("%s: x-idempotent names its message, but the operation takes no Idempotency-Key", id)
	}
	if !keyed {
		return nil
	}
	params := value(op, "parameters")
	if params == nil {
		params = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		op.Content = append(op.Content, scalar("parameters"), params)
	}
	for _, p := range params.Content {
		if ref := value(p, "$ref"); ref != nil && ref.Value == idempotencyKey {
			return fmt.Errorf("%s: names the Idempotency-Key; the bundle adds it", id)
		}
	}
	params.Content = append(params.Content, reference(idempotencyKey))
	responses := value(op, "responses")
	if responses == nil {
		return nil
	}
	answers := slices.Clone(keyAnswers)
	for _, a := range keptAbout(op) {
		if value(responses, a[0]) != nil {
			return fmt.Errorf("%s: states a %s; x-idempotent adds it", id, a[0])
		}
		answers = append(answers, a)
	}
	slices.SortFunc(answers, func(a, b [2]string) int { return strings.Compare(a[0], b[0]) })
	for _, a := range answers {
		if value(responses, a[0]) == nil {
			beforeDefault(responses, a[0], a[1])
		}
	}
	return nil
}

// keptAbout are the answers, by status, a keyed operation gives for what
// its kept answer is about: 410 once the posted message, or what it
// created, is gone; for what it created also 403, whose problem names it
// (created-unreadable) when the caller may not read it, and is any other
// refusal of the create otherwise.
func keptAbout(op *yaml.Node) [][2]string {
	switch {
	case about(op) != "":
		return [][2]string{{"410", messageGone}}
	case readOf(op) != "":
		return [][2]string{{"403", createdUnreadable}, {"410", createdGone}}
	default:
		return nil
	}
}
