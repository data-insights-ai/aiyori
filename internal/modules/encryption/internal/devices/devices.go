// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package devices is the authentication service's part of MLS: each
// browser (or client with an API key) a person uses is a device with its
// own signature key, certified by the person's identity key (account),
// and keeps KeyPackages here for others to add it to a group. The server
// checks the certificate, so an API key or the operator cannot slip a
// device in without the person's identity key, and members' browsers
// check it again (docs/adr/0006-end-to-end-encryption.md).
package devices

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/account"
)

// Limits of devices and KeyPackages.
const (
	// SignatureKeySize is an Ed25519 public key's, the signature scheme of
	// the ciphersuite (MLS_128_DHKEMX25519_AES128GCM_SHA256_Ed25519).
	SignatureKeySize = 32
	MaxDevices       = 20
	// MaxDevicesEver is the most devices a person registers in all,
	// revoked ones too, which bounds the revocations a channel's group
	// lists; MaxRegistrations a day (the "device-registrations" limiter).
	MaxDevicesEver   = 200
	MaxRegistrations = 10
	MaxKeyPackage    = 16 << 10
	// MaxKeyPackageUpload is the most KeyPackages one upload adds, and
	// MaxKeyPackages the most a device keeps.
	MaxKeyPackageUpload = 100
	MaxKeyPackages      = 200
	MaxName             = 80
)

// certificateLabel starts what a person's identity key signs for a
// device; the browser signs the same bytes (CertificateMessage).
const certificateLabel = "aiyori device certificate v1\x00"

// CertificateMessage is what a person's identity key signs to certify a
// device: the label, the person's id (16 bytes) and the device's MLS
// signature key.
func CertificateMessage(userID uuid.UUID, signatureKey []byte) []byte {
	msg := append([]byte(certificateLabel), userID[:]...)
	return append(msg, signatureKey...)
}

// revocationLabel starts what a person's identity key signs to revoke a
// device.
const revocationLabel = "aiyori device revocation v1\x00"

// RevocationMessage is what a person's identity key signs to revoke a
// device: the label, the person's id and the device's signature key.
// Members' browsers stop trusting a device on this signature alone, not
// on the server's word (docs/adr/0006).
func RevocationMessage(userID uuid.UUID, signatureKey []byte) []byte {
	msg := append([]byte(revocationLabel), userID[:]...)
	return append(msg, signatureKey...)
}

// Device is one client of a person.
type Device struct {
	ID           uuid.UUID
	UserID       uuid.UUID
	Name         string
	SignatureKey []byte
	Certificate  []byte
	CreatedAt    time.Time
	RevokedAt    *time.Time
	// Revocation is the identity key's signature that revoked it
	// (RevocationMessage), nil for one revoked by a reset or an erasure.
	Revocation []byte
	// KeyPackages counts what it keeps; only in its owner's list.
	KeyPackages int
}

// Store keeps devices and KeyPackages.
type Store interface {
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	encryption.Emitter

	InsertDevice(ctx context.Context, d Device) error
	Device(ctx context.Context, id uuid.UUID) (Device, error)
	// DevicesOf are the devices of people that are not revoked, oldest
	// first.
	DevicesOf(ctx context.Context, userIDs []uuid.UUID) ([]Device, error)
	// CountDevicesOf counts the person's devices, revoked ones too.
	CountDevicesOf(ctx context.Context, userID uuid.UUID) (int, error)
	// RevokedDevicesOf are the devices of people that their owner revoked
	// with a signature, oldest first.
	RevokedDevicesOf(ctx context.Context, userIDs []uuid.UUID) ([]Device, error)
	// DevicesByID are the devices of the ids, revoked or not.
	DevicesByID(ctx context.Context, ids []uuid.UUID) ([]Device, error)
	// RevokeDevice marks it revoked with its revocation and deletes its
	// KeyPackages and the welcomes waiting for it.
	RevokeDevice(ctx context.Context, id uuid.UUID, at time.Time, revocation []byte) error
	// AddKeyPackages keeps KeyPackages handed out once each, and replaces
	// the last-resort one when lastResort is not nil.
	AddKeyPackages(ctx context.Context, deviceID uuid.UUID, packages [][]byte, lastResort []byte, at time.Time) error
	// CountKeyPackages counts those handed out once.
	CountKeyPackages(ctx context.Context, deviceID uuid.UUID) (int, error)
	// ClaimKeyPackage hands out the device's oldest KeyPackage and deletes
	// it; with none left, its last-resort one, which stays (RFC 9420
	// section 16.8); ErrNotFound for none.
	ClaimKeyPackage(ctx context.Context, deviceID uuid.UUID) ([]byte, error)
	// GroupsOf are the channels whose group holds a device of the person.
	GroupsOf(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
}

// Service is the devices part.
type Service struct {
	store         Store
	account       *account.Service
	audit         encryption.Audit
	registrations encryption.Limiter
	now           func() time.Time
}

// New returns the part on its store and the account part, whose identity
// keys certify devices; registrations bounds a person's registrations a
// day (none: unbounded, a test's core).
func New(store Store, keys *account.Service, a encryption.Audit, registrations encryption.Limiter, now func() time.Time) *Service {
	return &Service{store: store, account: keys, audit: a, registrations: registrations, now: now}
}

// Register adds a device of the caller, certified by their identity key:
// the certificate is the signature of CertificateMessage. A person keeps
// at most MaxDevices and registers at most MaxDevicesEver in all and
// MaxRegistrations a day (ErrRateLimited).
func (s *Service) Register(ctx context.Context, name string, signatureKey, certificate []byte) (Device, error) {
	p, err := encryption.Caller(ctx)
	if err != nil {
		return Device{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxName || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' }) {
		return Device{}, fmt.Errorf("%w: name: 1 to %d characters", encryption.ErrInvalidInput, MaxName)
	}
	if len(signatureKey) != SignatureKeySize || len(certificate) != ed25519.SignatureSize {
		return Device{}, fmt.Errorf("%w: signatureKey and certificate: an Ed25519 key and signature", encryption.ErrInvalidInput)
	}
	keys, err := s.account.IdentityKeys(ctx, []uuid.UUID{p.UserID})
	if err != nil {
		return Device{}, err
	}
	identityKey, ok := keys[p.UserID]
	if !ok {
		return Device{}, fmt.Errorf("%w: set up your keys first", encryption.ErrConflict)
	}
	if !ed25519.Verify(identityKey, CertificateMessage(p.UserID, signatureKey), certificate) {
		return Device{}, fmt.Errorf("%w: certificate: not signed by your identity key", encryption.ErrInvalidInput)
	}
	if err := s.mayRegister(ctx, p.UserID); err != nil {
		return Device{}, err
	}
	d := Device{ID: uuid.NewV7(), UserID: p.UserID, Name: name, SignatureKey: signatureKey, Certificate: certificate, CreatedAt: s.now()}
	if err := s.store.InTx(ctx, func(ctx context.Context, tx Store) error { return insert(ctx, tx, d) }); err != nil {
		return Device{}, err
	}
	encryption.Record(ctx, s.audit, p, audit.EncryptionDeviceAdded, "devices/"+d.ID.String(), nil)
	return d, nil
}

// mayRegister counts a registration of the person's against the day's.
func (s *Service) mayRegister(ctx context.Context, userID uuid.UUID) error {
	if s.registrations == nil {
		return nil
	}
	ok, _, err := s.registrations.Allow(ctx, userID.String())
	if err != nil {
		return fmt.Errorf("ask the limiter: %w", err)
	}
	if !ok {
		return fmt.Errorf("%w: at most %d devices a day", encryption.ErrRateLimited, MaxRegistrations)
	}
	return nil
}

// insert adds the device within the person's limits and tells their tabs.
func insert(ctx context.Context, tx Store, d Device) error {
	active, err := tx.DevicesOf(ctx, []uuid.UUID{d.UserID})
	if err != nil {
		return err
	}
	if len(active) >= MaxDevices {
		return fmt.Errorf("%w: at most %d devices; remove one first", encryption.ErrConflict, MaxDevices)
	}
	all, err := tx.CountDevicesOf(ctx, d.UserID)
	if err != nil {
		return err
	}
	if all >= MaxDevicesEver {
		return fmt.Errorf("%w: at most %d devices in all", encryption.ErrRateLimited, MaxDevicesEver)
	}
	if err := tx.InsertDevice(ctx, d); err != nil {
		return err
	}
	return changed(ctx, tx, d.UserID)
}

// changed tells the person's tabs and the channels where one of their
// devices is in the group that their devices changed.
func changed(ctx context.Context, tx Store, userID uuid.UUID) error {
	channels, err := tx.GroupsOf(ctx, userID)
	if err != nil {
		return err
	}
	for _, c := range channels {
		if err := tx.Emit(ctx, encryption.Event{Type: encryption.DevicesChanged, ChannelID: c, UserID: userID}); err != nil {
			return err
		}
	}
	return tx.Emit(ctx, encryption.Event{Type: encryption.DevicesChanged, UserID: userID})
}

// Mine lists the caller's devices that are not revoked, with how many
// KeyPackages each keeps.
func (s *Service) Mine(ctx context.Context) ([]Device, error) {
	p, err := encryption.Caller(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.store.DevicesOf(ctx, []uuid.UUID{p.UserID})
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].KeyPackages, err = s.store.CountKeyPackages(ctx, list[i].ID); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// own is the caller's device that is not revoked; another's or a revoked
// one is ErrNotFound.
func (s *Service) own(ctx context.Context, id uuid.UUID) (Device, error) {
	p, err := encryption.Caller(ctx)
	if err != nil {
		return Device{}, err
	}
	d, err := s.store.Device(ctx, id)
	if err != nil {
		return Device{}, err
	}
	if d.UserID != p.UserID || d.RevokedAt != nil {
		return Device{}, encryption.ErrNotFound
	}
	return d, nil
}

// Own is the caller's device that is not revoked, for the other parts.
func (s *Service) Own(ctx context.Context, id uuid.UUID) (Device, error) { return s.own(ctx, id) }

// Revoke removes one of the caller's devices, signed by their identity
// key (RevocationMessage): it is never added to a group again, and the
// members of its groups remove it before they write again (chat.Epochs).
func (s *Service) Revoke(ctx context.Context, id uuid.UUID, revocation []byte) error {
	d, err := s.own(ctx, id)
	if err != nil {
		return err
	}
	p, _ := encryption.Caller(ctx)
	keys, err := s.account.IdentityKeys(ctx, []uuid.UUID{d.UserID})
	if err != nil {
		return err
	}
	if len(revocation) != ed25519.SignatureSize || !ed25519.Verify(keys[d.UserID], RevocationMessage(d.UserID, d.SignatureKey), revocation) {
		return fmt.Errorf("%w: revocation: the identity key's signature of the device", encryption.ErrInvalidInput)
	}
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.RevokeDevice(ctx, d.ID, s.now(), revocation); err != nil {
			return err
		}
		return changed(ctx, tx, d.UserID)
	})
	if err == nil {
		encryption.Record(ctx, s.audit, p, audit.EncryptionDeviceRemoved, "devices/"+d.ID.String(), nil)
	}
	return err
}

// AddKeyPackages keeps KeyPackages of one of the caller's devices, each an
// MLSMessage of wire format mls_key_package the server does not read.
// lastResort, when not nil, replaces the device's last-resort KeyPackage.
func (s *Service) AddKeyPackages(ctx context.Context, deviceID uuid.UUID, packages [][]byte, lastResort []byte) (int, error) {
	d, err := s.own(ctx, deviceID)
	if err != nil {
		return 0, err
	}
	if len(packages)+len(lastResort) == 0 || len(packages) > MaxKeyPackageUpload {
		return 0, fmt.Errorf("%w: keyPackages: 1 to %d, or a lastResort", encryption.ErrInvalidInput, MaxKeyPackageUpload)
	}
	if lastResort != nil {
		if err := encryption.Bytes("lastResort", lastResort, MaxKeyPackage); err != nil {
			return 0, err
		}
	}
	for _, kp := range packages {
		if err := encryption.Bytes("keyPackages", kp, MaxKeyPackage); err != nil {
			return 0, err
		}
	}
	var total int
	err = s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		n, err := tx.CountKeyPackages(ctx, d.ID)
		if err != nil {
			return err
		}
		if total = n + len(packages); total > MaxKeyPackages {
			return fmt.Errorf("%w: a device keeps at most %d KeyPackages", encryption.ErrConflict, MaxKeyPackages)
		}
		return tx.AddKeyPackages(ctx, d.ID, packages, lastResort, s.now())
	})
	return total, err
}

// Active are the devices of people that are not revoked. It checks no
// caller: the groups part asks it for the members of a channel.
func (s *Service) Active(ctx context.Context, userIDs []uuid.UUID) ([]Device, error) {
	return s.store.DevicesOf(ctx, userIDs)
}

// Revoked are the devices of people that their owner revoked with a
// signature of their current identity key (identityKeys, by person);
// revocations under an earlier key are left out, as the browsers that
// trust the new key would not take them. Register bounds the list to
// MaxDevicesEver a person. It checks no caller: the groups part lists
// them for the members of a channel, whose browsers keep each revocation
// they verify.
func (s *Service) Revoked(ctx context.Context, identityKeys map[uuid.UUID][]byte) ([]Device, error) {
	revoked, err := s.store.RevokedDevicesOf(ctx, slices.Collect(maps.Keys(identityKeys)))
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(revoked, func(d Device) bool {
		key := identityKeys[d.UserID]
		return len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, RevocationMessage(d.UserID, d.SignatureKey), d.Revocation)
	}), nil
}

// ByID are devices, revoked or not. It checks no caller.
func (s *Service) ByID(ctx context.Context, ids []uuid.UUID) ([]Device, error) {
	return s.store.DevicesByID(ctx, ids)
}

// Device is a device, revoked or not. It checks no caller.
func (s *Service) Device(ctx context.Context, id uuid.UUID) (Device, error) {
	return s.store.Device(ctx, id)
}

// Claim hands out one KeyPackage of each device, in a transaction of its
// own; a device that has none is left out. It checks no caller: the
// groups part checked that the devices belong to a channel's members.
// The devices are claimed in id order, so two claims of overlapping
// devices lock their rows in the same order and never deadlock.
func (s *Service) Claim(ctx context.Context, deviceIDs []uuid.UUID) (map[uuid.UUID][]byte, error) {
	ids := slices.Clone(deviceIDs)
	slices.SortFunc(ids, uuid.UUID.Compare)
	out := map[uuid.UUID][]byte{}
	return out, s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		for _, id := range ids {
			kp, err := tx.ClaimKeyPackage(ctx, id)
			switch {
			case errors.Is(err, encryption.ErrNotFound):
				continue
			case err != nil:
				return err
			}
			out[id] = kp
		}
		return nil
	})
}
