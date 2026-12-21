// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package signon_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// claimed records the claims a sign-in applied.
type claimed struct {
	users  []uuid.UUID
	groups [][]string
	fail   error
}

func (c *claimed) ApplyClaims(_ context.Context, _, userID uuid.UUID, groups []string, _ bool) error {
	c.users, c.groups = append(c.users, userID), append(c.groups, groups)
	return c.fail
}

func TestASignInAppliesTheGroupClaim(t *testing.T) {
	s := newSignOnHarness(t)
	c := &claimed{}
	s.signOns.SetGroupClaims(c)
	bob := s.linkBob()
	s.flow.Person.Groups = []string{"ops"}
	s.ssoSession("idp-1", signon.SignOnStart{})
	if !slices.Equal(c.users, []uuid.UUID{bob.User.ID}) || !slices.Equal(c.groups[0], []string{"ops"}) {
		t.Fatalf("applied %v %v", c.users, c.groups)
	}

	// A failure is audited and fails no sign-in.
	c.fail = errors.New("the groups are down")
	s.ssoSession("idp-2", signon.SignOnStart{})
	if e := s.lastEntry(); e.Action != audit.GroupClaimFailed || e.Actor != bob.User.ID {
		t.Fatalf("audited %+v", e)
	}

}

// A guest's sign-in applies no group claim, whatever the claim lists, so
// no group, and through it no channel, takes them (docs/explanation/user-groups.md).
func TestAGuestsSignInAppliesNoGroupClaim(t *testing.T) {
	s := newSignOnHarness(t)
	c := &claimed{}
	s.signOns.SetGroupClaims(c)
	guest := s.guest("sub-guest")
	s.flow.Person.Groups = []string{"ops"}
	out, err := s.signOn(context.Background(), signon.SignOnStart{})
	if err != nil || out.SignedIn == nil || out.SignedIn.User.ID != guest.User.ID {
		t.Fatalf("the guest signs in: %+v, %v", out, err)
	}
	if len(c.users) != 0 {
		t.Fatalf("a guest's claim was applied: %v", c.users)
	}
}
