// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"slices"
	"testing"
	"uuid"
)

// A connection's tokens are sealed to its account too, so one account's
// tokens never open as another's; a remote server's connection, which has
// no account, keeps the binding it was sealed with before accounts; an
// own app's are bound to its client.
func TestTokensAreBoundToTheirAccount(t *testing.T) {
	c := Connection{ServerID: uuid.NewV7(), Side: SidePerson, OwnerID: uuid.NewV7()}
	before := []string{"connector-connection", c.ServerID.String(), string(SidePerson), c.OwnerID.String()}
	if got := binding(c); !slices.Equal(got, before) {
		t.Errorf("a remote server's binding %v", got)
	}
	c.Account = "ada@example.com"
	other := c
	other.Account = "ada@work.example"
	if got := binding(c); !slices.Equal(got, append(before, "ada@example.com")) || slices.Equal(got, binding(other)) {
		t.Errorf("an account's binding %v", got)
	}
	// An own app's tokens open only for its client.
	own := c
	own.App, own.ClientID = AppOwn, "own-1"
	if got := binding(own); slices.Equal(got, binding(c)) || got[len(got)-1] != "own-1" {
		t.Errorf("an own app's binding %v", got)
	}
}
