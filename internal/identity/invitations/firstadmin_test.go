// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invitations_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
)

// An instance's configuration invites its first admin on every deploy:
// a new link while nobody redeemed one, nothing once an admin exists.
func TestTheFirstAdminIsInvitedUntilThereIsOne(t *testing.T) {
	h := identitytest.NewStack(t)
	first, err := h.Invitations.FirstAdmin(t.Context(), "ada@example.org")
	if err != nil || first.Link == "" {
		t.Fatalf("first invitation: %+v, %v", first, err)
	}
	again, err := h.Invitations.FirstAdmin(t.Context(), "ada@example.org")
	if err != nil || again.Link == "" || again.Link == first.Link {
		t.Fatalf("a second deploy before the link was redeemed: %+v, %v; want a new link", again, err)
	}
	h.Register(again.Link, "Ada")

	issued, err := h.Invitations.FirstAdmin(t.Context(), "ada@example.org")
	if !errors.Is(err, invitations.ErrHasAdmin) || issued.Link != "" {
		t.Errorf("with an admin: %+v, %v; want ErrHasAdmin and no link", issued, err)
	}
}
