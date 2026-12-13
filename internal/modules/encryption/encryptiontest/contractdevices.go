// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package encryptiontest

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
)

func storedDevices(t *testing.T, s Stores) {
	ctx, d := t.Context(), s.Devices()
	ada, bob := uuid.NewV7(), uuid.NewV7()
	if _, err := d.Device(ctx, uuid.NewV7()); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("an unknown device: %v", err)
	}
	first, second, bobs := newDevice(ada), newDevice(ada), newDevice(bob)
	revoked := at
	first.RevokedAt, first.Revocation = &revoked, testBytes(3, 64)
	insertDevices(t, d, second, bobs, first)
	taken := newDevice(ada)
	taken.ID = first.ID
	if err := d.InsertDevice(ctx, taken); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("a taken id: %v", err)
	}
	taken = newDevice(ada)
	taken.SignatureKey = first.SignatureKey
	if err := d.InsertDevice(ctx, taken); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("a taken signature key: %v", err)
	}
	got, err := d.Device(ctx, first.ID)
	if err != nil || got.UserID != ada || got.Name != first.Name ||
		!bytes.Equal(got.SignatureKey, first.SignatureKey) || !bytes.Equal(got.Certificate, first.Certificate) ||
		!got.CreatedAt.Equal(at) || got.RevokedAt != nil || got.Revocation != nil {
		t.Errorf("as inserted, not revoked: %+v, %v", got, err)
	}
	if list, err := d.DevicesOf(ctx, []uuid.UUID{ada, bob}); err != nil || !slices.Equal(ids(list, deviceID), []uuid.UUID{first.ID, second.ID, bobs.ID}) {
		t.Errorf("ada's and bob's, by id: %+v, %v", list, err)
	}
	list, err := d.DevicesByID(ctx, []uuid.UUID{bobs.ID, uuid.NewV7(), first.ID})
	if err != nil || !slices.Equal(ids(list, deviceID), []uuid.UUID{first.ID, bobs.ID}) {
		t.Errorf("by their ids: %+v, %v", list, err)
	}
	devicesRevoked(t, d, ada, first, second)
}

// devicesRevoked: a revocation counts once; the device stays counted and
// listed as revoked; an unknown one is no error and no device.
func devicesRevoked(t *testing.T, d devices.Store, ada uuid.UUID, kept, revoked devices.Device) {
	ctx := t.Context()
	revocation := testBytes(5, 64)
	if err := d.RevokeDevice(ctx, revoked.ID, at.Add(time.Hour), revocation); err != nil {
		t.Fatal(err)
	}
	if err := d.RevokeDevice(ctx, revoked.ID, at.Add(2*time.Hour), testBytes(6, 64)); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Device(ctx, revoked.ID); got.RevokedAt == nil || !got.RevokedAt.Equal(at.Add(time.Hour)) || !bytes.Equal(got.Revocation, revocation) {
		t.Errorf("the first revocation stays: %+v", got)
	}
	if list, _ := d.DevicesOf(ctx, []uuid.UUID{ada}); !slices.Equal(ids(list, deviceID), []uuid.UUID{kept.ID}) {
		t.Errorf("ada's not revoked: %+v", list)
	}
	if list, _ := d.RevokedDevicesOf(ctx, []uuid.UUID{ada}); !slices.Equal(ids(list, deviceID), []uuid.UUID{revoked.ID}) {
		t.Errorf("ada's revoked: %+v", list)
	}
	if n, err := d.CountDevicesOf(ctx, ada); err != nil || n != 2 {
		t.Errorf("ada's count, revoked ones too: %d, %v", n, err)
	}
	unknown := uuid.NewV7()
	if err := d.RevokeDevice(ctx, unknown, at, revocation); err != nil {
		t.Errorf("revoking none: %v", err)
	}
	if list, _ := d.DevicesByID(ctx, []uuid.UUID{unknown}); len(list) != 0 {
		t.Errorf("revoking none made one: %+v", list)
	}
}

func keyPackages(t *testing.T, s Stores) {
	ctx, d := t.Context(), s.Devices()
	if err := d.AddKeyPackages(ctx, uuid.NewV7(), [][]byte{[]byte("test kp")}, nil, at); err == nil {
		t.Error("KeyPackages of no device were stored")
	}
	dev := newDevice(uuid.NewV7())
	insertDevices(t, d, dev)
	if _, err := d.ClaimKeyPackage(ctx, dev.ID); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("none: %v", err)
	}
	if err := d.AddKeyPackages(ctx, dev.ID, [][]byte{[]byte("test kp 1"), []byte("test kp 2")}, nil, at); err != nil {
		t.Fatal(err)
	}
	if err := d.AddKeyPackages(ctx, dev.ID, [][]byte{[]byte("test kp 3")}, []byte("test last 1"), at); err != nil {
		t.Fatal(err)
	}
	if n, err := d.CountKeyPackages(ctx, dev.ID); err != nil || n != 3 {
		t.Errorf("handed out once: %d, %v", n, err)
	}
	for _, want := range []string{"test kp 1", "test kp 2", "test kp 3", "test last 1", "test last 1"} {
		if kp, err := d.ClaimKeyPackage(ctx, dev.ID); err != nil || string(kp) != want {
			t.Errorf("claimed %q, %v; want %q", kp, err, want)
		}
	}
	if n, _ := d.CountKeyPackages(ctx, dev.ID); n != 0 {
		t.Errorf("left: %d", n)
	}
	if err := d.AddKeyPackages(ctx, dev.ID, nil, []byte("test last 2"), at); err != nil {
		t.Fatal(err)
	}
	if kp, _ := d.ClaimKeyPackage(ctx, dev.ID); string(kp) != "test last 2" {
		t.Errorf("the replaced last resort: %q", kp)
	}
	if err := d.AddKeyPackages(ctx, dev.ID, [][]byte{[]byte("test kp 4")}, nil, at); err != nil {
		t.Fatal(err)
	}
	if err := d.RevokeDevice(ctx, dev.ID, at, testBytes(3, 64)); err != nil {
		t.Fatal(err)
	}
	if kp, err := d.ClaimKeyPackage(ctx, dev.ID); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("a revoked device's: %q, %v", kp, err)
	}
}
