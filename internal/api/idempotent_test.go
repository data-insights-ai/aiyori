// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package api_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// secretField names a field that holds or carries a secret: a token, a
// secret, a key, a password or a link that signs in or invites.
var secretField = regexp.MustCompile(`(?i)(token|secret|password|key$|link)`)

// notSecrets are fields whose names match secretField and that hold
// what every reader of the answer sees anyway, each with why.
var notSecrets = map[string]string{
	"authorLink": "the link a card's author shows every reader",
	"titleLink":  "the link of a card's title, shown every reader",
}

// The answer to a request with an Idempotency-Key is stored for 24 hours
// (internal/app/idempotency), so no operation that takes one answers a
// secret: an API key, a webhook's token or an invitation link never sits
// in that store (the bundle keys only content-free answers and those
// about a message, internal/module/cmd/modgen; this checks by name). An
// answer that is a Message names it (x-idempotent: id), so that its edit
// or deletion replaces the kept text.
func TestNoKeptAnswerHoldsASecret(t *testing.T) {
	spec, err := api.SignedSpec()
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			if op.Parameters.GetByInAndName(openapi3.ParameterInHeader, "Idempotency-Key") == nil {
				continue
			}
			kept = append(kept, op.OperationID)
			if field := answerSecret(op); field != "" {
				t.Errorf("%s %s keeps its answer, whose field %s holds a secret", method, path, field)
			}
			checkAbout(t, spec, op)
		}
	}
	if !strings.Contains(strings.Join(kept, " "), "PostMessage") || !strings.Contains(strings.Join(kept, " "), "PostWebhookMessage") {
		t.Errorf("keyed: %v", kept)
	}
}

// checkAbout checks what a keyed op's answer is kept about.
func checkAbout(t *testing.T, spec *openapi3.T, op *openapi3.Operation) {
	t.Helper()
	about, _ := op.Extensions["x-idempotent"].(string)
	if read, ok := strings.CutPrefix(about, "get "); ok {
		// A create kept by its id: the replay answers what the read
		// answers, so neither may hold a one-time secret.
		about = "id"
		if field := answerSecret(getOf(spec, read)); field != "" {
			t.Errorf("%s replays %s, whose field %s holds a secret", op.OperationID, read, field)
		}
	}
	if about == "" && answersMessage(op) {
		t.Errorf("%s answers a Message without naming it: x-idempotent: id", op.OperationID)
	}
	if about != "" && !answersAbout(op, about) {
		t.Errorf("%s keeps its answer about %s, which not every answer names as a uuid", op.OperationID, about)
	}
}

// answersMessage reports whether a 2xx answer of op is a Message.
func answersMessage(op *openapi3.Operation) bool {
	for code, r := range op.Responses.Map() {
		if !strings.HasPrefix(code, "2") || r.Value == nil {
			continue
		}
		for _, media := range r.Value.Content {
			if media.Schema.Ref == "#/components/schemas/Message" {
				return true
			}
		}
	}
	return false
}

// answersAbout reports whether every 2xx JSON answer of op has the
// required uuid field about, the message a kept answer is deleted with.
func answersAbout(op *openapi3.Operation, about string) bool {
	for code, r := range op.Responses.Map() {
		if !strings.HasPrefix(code, "2") || r.Value == nil {
			continue
		}
		for _, media := range r.Value.Content {
			if !names(media.Schema.Value, about) {
				return false
			}
		}
	}
	return true
}

// names reports whether s, or a schema it is composed of, has the required
// uuid field about.
func names(s *openapi3.Schema, about string) bool {
	if field := s.Properties[about]; field != nil && field.Value.Format == "uuid" && slices.Contains(s.Required, about) {
		return true
	}
	return slices.ContainsFunc(s.AllOf, func(part *openapi3.SchemaRef) bool { return names(part.Value, about) })
}

// answerSecret is the first field of a 2xx answer of op that holds a
// secret; "" for none.
func answerSecret(op *openapi3.Operation) string {
	for code, r := range op.Responses.Map() {
		if !strings.HasPrefix(code, "2") || r.Value == nil {
			continue
		}
		for _, media := range r.Value.Content {
			if field := secretIn(media.Schema, map[*openapi3.Schema]bool{}); field != "" {
				return field
			}
		}
	}
	return ""
}

// secretIn is the first field of the schema, at any depth, whose name
// says it holds a secret; "" for none.
func secretIn(ref *openapi3.SchemaRef, seen map[*openapi3.Schema]bool) string {
	if ref == nil || ref.Value == nil || seen[ref.Value] {
		return ""
	}
	s := ref.Value
	seen[s] = true
	for name, p := range s.Properties {
		if _, shown := notSecrets[name]; !shown && secretField.MatchString(name) && text(p) {
			return name
		}
		if f := secretIn(p, seen); f != "" {
			return name + "." + f
		}
	}
	for _, sub := range append(append(append(openapi3.SchemaRefs{s.Items}, s.AllOf...), s.OneOf...), s.AnyOf...) {
		if f := secretIn(sub, seen); f != "" {
			return f
		}
	}
	return ""
}

// getOf is the GET whose operationId is id, as the contract spells it.
func getOf(spec *openapi3.T, id string) *openapi3.Operation {
	for _, item := range spec.Paths.Map() {
		if item.Get != nil && strings.EqualFold(item.Get.OperationID, id) {
			return item.Get
		}
	}
	return &openapi3.Operation{Responses: openapi3.NewResponses()}
}

// text reports whether a field may hold text: a flag, a number or a time
// holds no secret.
func text(p *openapi3.SchemaRef) bool {
	if p == nil || p.Value == nil {
		return true
	}
	t := p.Value.Type
	if t != nil && len(*t) > 0 && !t.Includes(openapi3.TypeString) && !t.Includes(openapi3.TypeObject) && !t.Includes(openapi3.TypeArray) {
		return false
	}
	return p.Value.Format != "date-time"
}
