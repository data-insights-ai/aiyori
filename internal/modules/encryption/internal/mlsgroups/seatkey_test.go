// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mlsgroups_test

import (
	"bytes"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/encryptiontest"
)

// Chat checks a member's request by the key of their device in the group:
// not one outside it, revoked, or another's.
func TestSeatKeyIsOfAPersonsDeviceInTheGroup(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada, bob := h.SetUp(), h.SetUp()
	phone, outside, bobs := h.Device(ada), h.Device(ada), h.Device(bob, "kp")
	c := h.Encrypted(ada, bob)
	if _, err := h.Groups.Create(ada.Ctx, c.ID, phone.ID, encryptiontest.GroupInfo(c.ID, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Groups.Commit(ada.Ctx, c.ID, commit(c.ID, phone.ID, 0, []uuid.UUID{bobs.ID}, nil)); err != nil {
		t.Fatal(err)
	}
	key, err := h.Groups.SeatKey(t.Context(), c.ID, ada.ID, phone.ID)
	if err != nil || !bytes.Equal(key, phone.SignatureKey) {
		t.Errorf("ada's phone: %v", err)
	}
	h.Revoke(bob, bobs)
	for name, device := range map[string]struct{ person, id uuid.UUID }{
		"outside the group": {ada.ID, outside.ID}, "another's": {bob.ID, phone.ID}, "revoked": {bob.ID, bobs.ID},
	} {
		if _, err := h.Groups.SeatKey(t.Context(), c.ID, device.person, device.id); !errors.Is(err, chat.ErrNotFound) {
			t.Errorf("%s: %v, want none", name, err)
		}
	}
}
