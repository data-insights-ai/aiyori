// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package protocol_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/scim/internal/protocol"
)

// FuzzSCIMRequest reads arbitrary SCIM bodies and filters as the endpoint
// does: a resource, a PatchOp applied to a user and a group, and a list's
// filter. Its corpus is testdata/fuzz, the bodies of the recorded Okta
// and Entra sequences (scimtest/testdata) among it; go test -fuzz (make
// fuzz) explores further. Nothing panics, and every refusal is a SCIM
// error, which the endpoint answers with 400 and its scimType, never 500.
func FuzzSCIMRequest(f *testing.F) {
	member := uuid.MustParse("0193a5d0-0000-7000-8000-00000000a001")
	f.Fuzz(func(t *testing.T, body []byte, filter string) {
		scimError := func(what string, err error) {
			t.Helper()
			if _, ok := protocol.AsError(err); err != nil && !ok {
				t.Fatalf("%s of %q: %v is no SCIM error", what, body, err)
			}
		}
		_, err := protocol.ParseFilter(filter)
		scimError("the filter", err)
		_, err = protocol.ParsePath(filter)
		scimError("the path", err)
		if r, err := protocol.Decode(body); err != nil {
			scimError("the resource", err)
		} else {
			_, err = protocol.UserOf(r)
			scimError("the user", err)
			_, err = protocol.GroupOf(r)
			scimError("the group", err)
		}
		ops, err := protocol.ParsePatch(body)
		if err != nil {
			scimError("the patch", err)
			return
		}
		meta := protocol.Meta{Created: time.Unix(0, 0), Modified: time.Unix(0, 0), Location: "https://chat.example/scim"}
		user := protocol.UserResource(protocol.User{ID: member, UserName: "eva@contoso.example", DisplayName: "Eva", Active: true}, meta)
		if err := protocol.Apply(user, ops); err != nil {
			scimError("the user's patch", err)
		} else {
			_, err = protocol.UserOf(user)
			scimError("the patched user", err)
		}
		group := protocol.GroupResource(protocol.Group{ID: member, DisplayName: "R&D", Members: []uuid.UUID{member}}, meta,
			func(id uuid.UUID) string { return "https://chat.example/scim/Users/" + id.String() }, true)
		if err := protocol.Apply(group, ops); err != nil {
			scimError("the group's patch", err)
		} else {
			_, err = protocol.GroupOf(group)
			scimError("the patched group", err)
		}
	})
}
