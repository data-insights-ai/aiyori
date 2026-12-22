// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package encryptiontest

import (
	"bytes"
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/mlsgroups"
)

type deviceStore struct{ *Store }

func (d deviceStore) InTx(ctx context.Context, fn func(context.Context, devices.Store) error) error {
	return d.tx(func(s *Store) error { return fn(ctx, deviceStore{s}) })
}

// InsertDevice implements devices.Store: ErrConflict for a taken id or
// signature key, as the unique keys refuse them.
func (d deviceStore) InsertDevice(_ context.Context, dev devices.Device) error {
	defer d.lock()()
	for _, o := range d.data().devices {
		if o.ID == dev.ID || bytes.Equal(o.SignatureKey, dev.SignatureKey) {
			return encryption.ErrConflict
		}
	}
	dev.RevokedAt, dev.Revocation = nil, nil
	d.data().devices[dev.ID] = dev
	return nil
}

func (d deviceStore) Device(_ context.Context, id uuid.UUID) (devices.Device, error) {
	defer d.lock()()
	dev, ok := d.data().devices[id]
	if !ok {
		return devices.Device{}, encryption.ErrNotFound
	}
	return dev, nil
}

func (d deviceStore) DevicesOf(_ context.Context, userIDs []uuid.UUID) ([]devices.Device, error) {
	return d.devicesOf(userIDs, func(dev devices.Device) bool { return dev.RevokedAt == nil }), nil
}

func (d deviceStore) CountDevicesOf(_ context.Context, userID uuid.UUID) (int, error) {
	defer d.lock()()
	n := 0
	for _, dev := range d.data().devices {
		if dev.UserID == userID {
			n++
		}
	}
	return n, nil
}

func (d deviceStore) RevokedDevicesOf(_ context.Context, userIDs []uuid.UUID) ([]devices.Device, error) {
	return d.devicesOf(userIDs, func(dev devices.Device) bool { return dev.Revocation != nil }), nil
}

// devicesOf are the devices of the people that keep says, by id.
func (d deviceStore) devicesOf(userIDs []uuid.UUID, keep func(devices.Device) bool) []devices.Device {
	defer d.lock()()
	var out []devices.Device
	for _, dev := range d.data().devices {
		if keep(dev) && slices.Contains(userIDs, dev.UserID) {
			out = append(out, dev)
		}
	}
	slices.SortFunc(out, func(a, b devices.Device) int { return a.ID.Compare(b.ID) })
	return out
}

// RevokeDevice implements devices.Store: a device revoked before keeps
// its first revocation; its KeyPackages and welcomes go either way.
func (d deviceStore) RevokeDevice(_ context.Context, id uuid.UUID, at time.Time, revocation []byte) error {
	defer d.lock()()
	dev, ok := d.data().devices[id]
	if !ok || dev.RevokedAt != nil {
		delete(d.data().packages, id)
		delete(d.data().lastResort, id)
		d.data().welcomes = slices.DeleteFunc(d.data().welcomes, func(w mlsgroups.Welcome) bool { return w.DeviceID == id })
		return nil
	}
	d.revoke(id, at)
	dev = d.data().devices[id]
	dev.Revocation = revocation
	d.data().devices[id] = dev
	return nil
}

// DevicesByID implements devices.Store, by id.
func (d deviceStore) DevicesByID(_ context.Context, ids []uuid.UUID) ([]devices.Device, error) {
	defer d.lock()()
	var out []devices.Device
	for id, dev := range d.data().devices {
		if slices.Contains(ids, id) {
			out = append(out, dev)
		}
	}
	slices.SortFunc(out, func(a, b devices.Device) int { return a.ID.Compare(b.ID) })
	return out, nil
}

// AddKeyPackages implements devices.Store: of a device stored, as the
// KeyPackages' foreign key asks.
func (d deviceStore) AddKeyPackages(_ context.Context, deviceID uuid.UUID, packages [][]byte, lastResort []byte, _ time.Time) error {
	defer d.lock()()
	if _, ok := d.data().devices[deviceID]; !ok {
		return errNoRow
	}
	d.data().packages[deviceID] = append(d.data().packages[deviceID], packages...)
	if lastResort != nil {
		d.data().lastResort[deviceID] = lastResort
	}
	return nil
}

func (d deviceStore) CountKeyPackages(_ context.Context, deviceID uuid.UUID) (int, error) {
	defer d.lock()()
	return len(d.data().packages[deviceID]), nil
}

func (d deviceStore) ClaimKeyPackage(_ context.Context, deviceID uuid.UUID) ([]byte, error) {
	defer d.lock()()
	list := d.data().packages[deviceID]
	if len(list) == 0 {
		if last, ok := d.data().lastResort[deviceID]; ok {
			return last, nil
		}
		return nil, encryption.ErrNotFound
	}
	d.data().packages[deviceID] = list[1:]
	return list[0], nil
}

func (d deviceStore) GroupsOf(_ context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	defer d.lock()()
	var out []uuid.UUID
	for channel, seats := range d.data().seats {
		if slices.ContainsFunc(seats, func(id uuid.UUID) bool { return d.data().devices[id].UserID == userID }) {
			out = append(out, channel)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out, nil
}
