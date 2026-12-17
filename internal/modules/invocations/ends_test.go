// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// owning is h with Owners and Holds, so the events that ask who owns an
// agent and erasure run.
func owning(h handled, owners invocationstest.Owners) handled {
	holds := &invocationstest.Holds{}
	h.s = invocations.NewService(invocations.Ports{Store: h.store, Owners: owners, Holds: holds.Held, Now: h.clock.Now})
	return h
}

// Each event elsewhere that ends a read handle closes its open call and
// ends its handle, even before its envelope went out, and leaves another
// call open.
func TestEveryEventClosesItsCallAndEndsItsHandle(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reason invocations.EndReason
		event  func(h handled, inv invocations.Invocation, owner uuid.UUID) error
	}{
		{"the asker left", invocations.EndAskerLeft, func(h handled, inv invocations.Invocation, _ uuid.UUID) error {
			return h.s.MemberLeft(t.Context(), inv.ChannelID, inv.AskerID)
		}},
		{"the asker is disabled", invocations.EndAskerDisabled, func(h handled, inv invocations.Invocation, _ uuid.UUID) error {
			return h.s.AccountDisabled(t.Context(), inv.AskerID)
		}},
		{"the asker is erased", invocations.EndAskerErased, func(h handled, inv invocations.Invocation, _ uuid.UUID) error {
			return h.s.ErasePerson(t.Context(), inv.AskerID)
		}},
		{"the mention is edited", invocations.EndMentionEdited, func(h handled, inv invocations.Invocation, _ uuid.UUID) error {
			return h.s.MessageChanged(t.Context(), inv.MessageID, false)
		}},
		{"the mention is deleted", invocations.EndMentionDeleted, func(h handled, inv invocations.Invocation, _ uuid.UUID) error {
			return h.s.MessageChanged(t.Context(), inv.MessageID, true)
		}},
		{"the agent is disabled", invocations.EndAgentDisabled, func(h handled, inv invocations.Invocation, _ uuid.UUID) error {
			return h.s.AccountDisabled(t.Context(), inv.AgentID)
		}},
		{"a key of the agent is revoked", invocations.EndAccessRevoked, func(h handled, inv invocations.Invocation, _ uuid.UUID) error {
			return h.s.KeysChanged(t.Context(), inv.AgentID)
		}},
		{"the owner goes and the owner changes", invocations.EndOwnerChanged, func(h handled, _ invocations.Invocation, owner uuid.UUID) error {
			return h.s.AccountDisabled(t.Context(), owner)
		}},
		{"the owner left", invocations.EndOwnerLeft, func(h handled, inv invocations.Invocation, owner uuid.UUID) error {
			return h.s.MemberLeft(t.Context(), inv.ChannelID, owner)
		}},
		{"the owner opted out", invocations.EndRuntimeNone, func(h handled, inv invocations.Invocation, _ uuid.UUID) error {
			return h.s.Unreachable(t.Context(), inv.AgentID)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) { closesAndEnds(t, tc.reason, tc.event) })
	}
}

// closesAndEnds checks that event closes a call with its handle ended for
// reason, and leaves another's open.
func closesAndEnds(t *testing.T, reason invocations.EndReason, event func(h handled, inv invocations.Invocation, owner uuid.UUID) error) {
	owner := uuid.NewV7()
	h := handling(t)
	inv, token := h.external(t)
	other, otherToken := h.external(t)
	h = owning(h, invocationstest.Owners{owner: {inv.AgentID}})
	err := event(h, inv, owner)
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.store.Invocation(t.Context(), inv.ID)
	if err != nil || got.Outcome == "" {
		t.Errorf("the call stays open: %+v, %v", got, err)
	}
	handle, _, err := h.store.HandleOf(t.Context(), inv.ID)
	if err != nil || handle.EndReason != reason {
		t.Errorf("its handle ended for %q, %v", handle.EndReason, err)
	}
	err = h.read(t, inv, token)
	if !errors.Is(err, invocations.ErrHandleEnded) {
		t.Errorf("its handle reads: %v", err)
	}
	err = h.read(t, other, otherToken)
	if err != nil {
		t.Errorf("another call's handle: %v", err)
	}
}

// Without identity's owners an event about an owner fails rather than
// passes unheard.
func TestAnOwnersEventNeedsTheOwners(t *testing.T) {
	h := handling(t)
	inv, _ := h.external(t)
	err := h.s.MemberLeft(t.Context(), inv.ChannelID, inv.AskerID)
	if err == nil {
		t.Error("heard without owners")
	}
}
