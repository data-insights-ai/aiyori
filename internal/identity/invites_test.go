// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
)

func TestAnInvitationCannotBeAcceptedAfterItEnds(t *testing.T) {
	h := newHarness(t)
	invite, _ := h.invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	h.advance(24*time.Hour - time.Minute)
	start, err := h.accounts.BeginRegistration(context.Background(), tokenOf(t, invite.Link), "Bob", "Laptop")
	if err != nil {
		t.Fatal(err)
	}
	h.advance(2 * time.Minute) // the ceremony is still alive, the invitation is not
	answer := identitytest.Answer{Challenge: identitytest.Challenge(start.Options), CredentialID: []byte{1}, Handle: identitytest.Handle(start.Options)}
	if _, err := h.accounts.FinishRegistration(context.Background(), start.CeremonyID, answer.Encode(), ""); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("finish after expiry: %v, want ErrInviteInvalid", err)
	}
}
