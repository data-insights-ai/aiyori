// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package main

import (
	"fmt"
	"slices"

	"go.yaml.in/yaml/v3"
)

// What every operation has, stated once in api/core.yaml and added by the
// bundle: the 429 of the request limits, which count every request
// (internal/app/limits), and on every POST that creates or sends
// something (keyed) the Idempotency-Key that makes its retry safe, with
// the answers only a key gives: 409 while its first request is answered,
// 422 for a different body, and a 410 when x-idempotent names the
// message its answer is about (gone once that message is edited or
// deleted) or the GET that reads what it created (gone once that read
// does not answer it) (internal/app/idempotency).
const (
	tooManyRequests   = "#/components/responses/TooManyRequests"
	idempotencyKey    = "#/components/parameters/IdempotencyKey"
	messageGone       = "#/components/responses/MessageGone"
	createdGone       = "#/components/responses/CreatedGone"
	createdUnreadable = "#/components/responses/CreatedUnreadable"
)

// keyAnswers are the answers every keyed operation gets, by status.
var keyAnswers = [][2]string{
	{"409", "#/components/responses/IdempotencyKeyInFlight"},
	{"422", "#/components/responses/IdempotencyKeyReused"},
}

// everyOperation adds to each operation of the bundle, and to each
// signed endpoint's (which the request limits count per address), the
// request limits' 429, and the Idempotency-Key to each that is keyed. A
// fragment states neither itself.
func (c *contract) everyOperation() error {
	for _, item := range pairs(value(c.doc, "paths")) {
		for method, op := range pairs(item) {
			if !slices.Contains(methods, method) {
				continue
			}
			if err := addResponses(op); err != nil {
				return err
			}
			if err := addIdempotencyKey(op, c.keyed(method, op)); err != nil {
				return err
			}
			if err := c.checkRead(op); err != nil {
				return err
			}
		}
	}
	for _, op := range signedOperations(c.doc) {
		if err := addResponses(op); err != nil {
			return err
		}
		if err := addIdempotencyKey(op, about(op) != ""); err != nil {
			return err
		}
	}
	return nil
}

// signedOperations are the operations of the signed endpoints, which take
// a key only when x-idempotent names their message: the services that
// call them send no key otherwise.
func signedOperations(doc *yaml.Node) []*yaml.Node {
	var out []*yaml.Node
	for _, routes := range pairs(value(doc, "x-endpoints")) {
		for _, item := range pairs(routes) {
			for _, op := range operationsOf(item) {
				if access := value(op, "x-access"); access != nil && access.Value == "signed" {
					out = append(out, op)
				}
			}
		}
	}
	return out
}

// operationsOf are the operations of a path item, by method.
func operationsOf(item *yaml.Node) []*yaml.Node {
	var out []*yaml.Node
	for method, op := range pairs(item) {
		if slices.Contains(methods, method) {
			out = append(out, op)
		}
	}
	return out
}

// addResponses puts the 429 before the operation's default answer.
func addResponses(op *yaml.Node) error {
	responses := value(op, "responses")
	if responses == nil {
		return nil
	}
	if value(responses, "429") != nil {
		return fmt.Errorf("%s: states a 429; every operation has the request limits' (api/core.yaml TooManyRequests)"+
			", and its description names a limit of its own", value(op, "operationId").Value)
	}
	beforeDefault(responses, "429", tooManyRequests)
	return nil
}

// beforeDefault puts status, a reference to answer, before the default
// answer of responses.
func beforeDefault(responses *yaml.Node, status, answer string) {
	at := len(responses.Content)
	for i := 0; i+1 < len(responses.Content); i += 2 {
		if responses.Content[i].Value == "default" {
			at = i
		}
	}
	responses.Content = slices.Insert(responses.Content, at, quoted(status), reference(answer))
}

// reference is {$ref: to}.
func reference(to string) *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{scalar("$ref"), quoted(to)}}
}

// quoted is a string scalar written in double quotes, as the fragments
// write status codes and references.
func quoted(s string) *yaml.Node {
	n := scalar(s)
	n.Style = yaml.DoubleQuotedStyle
	return n
}
