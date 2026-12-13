// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package devices_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/encryptiontest"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
)

// A device counts only with a certificate of its owner's identity key, so
// neither an API key nor the server slips one in without that key.
func TestADeviceNeedsItsOwnersCertificate(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada, eve := h.SetUp(), h.SetUp()
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	_, err := h.Devices.Register(ada.Ctx, "Laptop", pub, ed25519.Sign(eve.Identity, devices.CertificateMessage(ada.ID, pub)))
	if !errors.Is(err, encryption.ErrInvalidInput) {
		t.Errorf("signed by someone else: %v", err)
	}
	_, err = h.Devices.Register(ada.Ctx, "Laptop", pub, ed25519.Sign(ada.Identity, devices.CertificateMessage(eve.ID, pub)))
	if !errors.Is(err, encryption.ErrInvalidInput) {
		t.Errorf("certified for someone else: %v", err)
	}
	ctx, _ := h.Person()
	if _, err := h.Devices.Register(ctx, "Laptop", pub, make([]byte, 64)); !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("without keys: %v", err)
	}
	key := h.Key(ada.ID, identity.ScopeEncryptionWrite)
	d, err := h.Devices.Register(key, "Bot", pub, ed25519.Sign(ada.Identity, devices.CertificateMessage(ada.ID, pub)))
	if err != nil {
		t.Fatalf("with an API key and the identity key: %v", err)
	}
	signed := ed25519.Sign(ada.Identity, devices.RevocationMessage(ada.ID, pub))
	if err := h.Devices.Revoke(eve.Ctx, d.ID, signed); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("revoking someone else's: %v", err)
	}
	// The server (or an API key without the identity key) cannot revoke a
	// device on members' browsers: they check the signature.
	if err := h.Devices.Revoke(ada.Ctx, d.ID, make([]byte, 64)); !errors.Is(err, encryption.ErrInvalidInput) {
		t.Errorf("revoking unsigned: %v", err)
	}
	if err := h.Devices.Revoke(ada.Ctx, d.ID, ed25519.Sign(ada.Identity, devices.CertificateMessage(ada.ID, pub))); !errors.Is(err, encryption.ErrInvalidInput) {
		t.Errorf("revoking with a certificate: %v", err)
	}
	if err := h.Devices.Revoke(ada.Ctx, d.ID, signed); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.Devices.Device(t.Context(), d.ID); string(got.Revocation) != string(signed) {
		t.Errorf("revocation kept: %x", got.Revocation)
	}
	if list, _ := h.Devices.Mine(ada.Ctx); len(list) != 0 {
		t.Errorf("after revoking: %+v", list)
	}
}

// KeyPackages are handed out once each; the last-resort one only when
// none is left, and it stays.
func TestTheLastResortKeyPackageStays(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada := h.SetUp()
	d := h.Device(ada, "one")
	if _, err := h.Devices.AddKeyPackages(ada.Ctx, d.ID, nil, []byte("last")); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Devices.AddKeyPackages(ada.Ctx, d.ID, [][]byte{[]byte("two")}, nil); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"one", "two", "last", "last"} {
		got, err := h.Devices.Claim(t.Context(), []uuid.UUID{d.ID})
		if err != nil || string(got[d.ID]) != want {
			t.Errorf("claim %q: %q, %v", want, got, err)
		}
	}
	if _, err := h.Devices.AddKeyPackages(ada.Ctx, d.ID, make([][]byte, devices.MaxKeyPackageUpload+1), nil); !errors.Is(err, encryption.ErrInvalidInput) {
		t.Errorf("too many at once: %v", err)
	}
	if _, err := h.Devices.AddKeyPackages(ada.Ctx, d.ID, nil, nil); !errors.Is(err, encryption.ErrInvalidInput) {
		t.Errorf("nothing: %v", err)
	}
}

// recording notes the devices whose KeyPackages a claim takes, in order.
type recording struct {
	devices.Store
	order *[]uuid.UUID
}

func (r recording) InTx(ctx context.Context, fn func(context.Context, devices.Store) error) error {
	return r.Store.InTx(ctx, func(ctx context.Context, tx devices.Store) error { return fn(ctx, recording{tx, r.order}) })
}

func (r recording) ClaimKeyPackage(ctx context.Context, id uuid.UUID) ([]byte, error) {
	*r.order = append(*r.order, id)
	return r.Store.ClaimKeyPackage(ctx, id)
}

// A claim takes the devices' KeyPackages in id order, whatever order it is
// asked in, so two claims of overlapping devices lock rows alike.
func TestClaimsTakeDevicesInIDOrder(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada := h.SetUp()
	ids := []uuid.UUID{h.Device(ada, "one").ID, h.Device(ada, "two").ID, h.Device(ada, "three").ID}
	var order []uuid.UUID
	service := devices.New(recording{h.Store.Devices(), &order}, h.Account, h.Audit, nil, h.Clock)
	asked := slices.Clone(ids)
	slices.SortFunc(asked, func(a, b uuid.UUID) int { return b.Compare(a) })
	if _, err := service.Claim(t.Context(), asked); err != nil {
		t.Fatal(err)
	}
	if !slices.IsSortedFunc(order, uuid.UUID.Compare) || len(order) != len(ids) {
		t.Errorf("claimed in order %v", order)
	}
	if !slices.IsSortedFunc(asked, func(a, b uuid.UUID) int { return b.Compare(a) }) {
		t.Error("the caller's list was reordered")
	}
}

// A person registers at most MaxRegistrations devices a day and
// MaxDevicesEver in all, revoked ones too, so the revocations a channel's
// group lists stay bounded.
func TestRegistrationsAreBounded(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada := h.SetUp()
	register := func() error {
		pub, _, _ := ed25519.GenerateKey(rand.Reader)
		_, err := h.Devices.Register(ada.Ctx, "Browser", pub, ed25519.Sign(ada.Identity, devices.CertificateMessage(ada.ID, pub)))
		return err
	}
	for range devices.MaxRegistrations {
		h.Revoke(ada, h.Device(ada))
	}
	if err := register(); !errors.Is(err, encryption.ErrRateLimited) {
		t.Errorf("one more today: %v", err)
	}
	h.Registrations.Most = 2 * devices.MaxDevicesEver // days later
	for range devices.MaxDevicesEver - devices.MaxRegistrations {
		h.Revoke(ada, h.Device(ada))
	}
	if err := register(); !errors.Is(err, encryption.ErrRateLimited) {
		t.Errorf("one more in all: %v", err)
	}
}

// The groups part lists only revocations signed by the person's current
// identity key: one under an earlier key no member's browser takes.
func TestRevokedAreThoseOfTheCurrentKey(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	ada := h.SetUp()
	d := h.Device(ada)
	h.Revoke(ada, d)
	current, _ := ada.Identity.Public().(ed25519.PublicKey)
	if got, err := h.Devices.Revoked(t.Context(), map[uuid.UUID][]byte{ada.ID: current}); err != nil || len(got) != 1 || got[0].ID != d.ID {
		t.Errorf("under the current key: %+v, %v", got, err)
	}
	renewed, _, _ := ed25519.GenerateKey(rand.Reader)
	if got, err := h.Devices.Revoked(t.Context(), map[uuid.UUID][]byte{ada.ID: renewed}); err != nil || len(got) != 0 {
		t.Errorf("under an earlier key: %+v, %v", got, err)
	}
}
