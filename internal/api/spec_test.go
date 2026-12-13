// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/data-insights-ai/aiyori/internal/api"
)

func TestOperationsCarryTheGeneratedNames(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	op := spec.Paths.Find("/users").Get
	if op == nil || op.OperationID != "ListUsers" {
		t.Fatalf("GET /users: %+v", op)
	}
}

func TestScopeFollowsTagMethodAndPermission(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ path, method, want string }{
		{"/users", "GET", "identity:admin-read"},
		{"/users/{userId}/disable", "POST", "identity:admin-write"},
		{"/channels/{channelId}/messages", "GET", "chat:read"},
		{"/channels/{channelId}/messages", "POST", "chat:write"},
	} {
		if got := api.Scope(c.method, spec.Paths.Find(c.path).GetOperation(c.method)); got != c.want {
			t.Errorf("%s %s: %s, want %s", c.method, c.path, got, c.want)
		}
	}
}

// Every list answers an object with its items and a cursor (ADR 0003), so
// a client pages every list alike, and a list that answers in one page
// today can page later without breaking it.
func TestEveryListAnswersItemsAndACursor(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			ok := op.Responses.Status(http.StatusOK)
			if ok == nil || ok.Value.Content.Get("application/json") == nil {
				continue
			}
			schema := ok.Value.Content.Get("application/json").Schema.Value
			named := strings.HasPrefix(op.OperationID, "List") || strings.HasPrefix(op.OperationID, "Search")
			items := schema.Properties["items"]
			if !named && (method != http.MethodGet || items == nil) {
				continue
			}
			if items == nil || !items.Value.Type.Is(openapi3.TypeArray) || schema.Properties["nextCursor"] == nil {
				t.Errorf("%s %s (%s) answers no items with a nextCursor", method, path, op.OperationID)
			}
		}
	}
}

// A cursor pages an answer and is a query parameter, so no request body
// offers a nextCursor: a request that reuses a list's answer schema would
// offer clients a field the server ignores. One that a released contract
// offered stays, deprecated, until the next minor (ADR 0033).
func TestNoRequestOffersACursor(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			if op.RequestBody == nil || op.RequestBody.Value == nil {
				continue
			}
			for media, content := range op.RequestBody.Value.Content {
				if cursor := content.Schema.Value.Properties["nextCursor"]; cursor != nil && !cursor.Value.Deprecated {
					t.Errorf("%s %s (%s): its %s body offers a nextCursor that is not deprecated",
						method, path, op.OperationID, media)
				}
			}
		}
	}
}
