// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/postgres/gen"
)

type deviceStore struct{ *Store }

var _ devices.Store = deviceStore{}

func (d deviceStore) InTx(ctx context.Context, fn func(context.Context, devices.Store) error) error {
	return d.inTx(ctx, func(ctx context.Context, s *Store) error { return fn(ctx, deviceStore{s}) })
}

func toDevice(r gen.EncryptionDevice) devices.Device {
	return devices.Device{
		ID: r.ID, UserID: r.UserID, Name: r.Name, SignatureKey: r.SignatureKey, Certificate: r.Certificate,
		CreatedAt: r.CreatedAt, RevokedAt: r.RevokedAt, Revocation: r.Revocation,
	}
}

func (d deviceStore) InsertDevice(ctx context.Context, dev devices.Device) error {
	return mapErr(d.q(ctx).InsertDevice(ctx, gen.InsertDeviceParams{
		ID: dev.ID, UserID: dev.UserID, Name: dev.Name, SignatureKey: dev.SignatureKey, Certificate: dev.Certificate, CreatedAt: dev.CreatedAt,
	}))
}

func (d deviceStore) Device(ctx context.Context, id uuid.UUID) (devices.Device, error) {
	r, err := d.q(ctx).Device(ctx, id)
	return toDevice(r), mapErr(err)
}

func (d deviceStore) DevicesOf(ctx context.Context, userIDs []uuid.UUID) ([]devices.Device, error) {
	return toDevices(d.q(ctx).DevicesOf(ctx, userIDs))
}

func (d deviceStore) CountDevicesOf(ctx context.Context, userID uuid.UUID) (int, error) {
	n, err := d.q(ctx).CountDevicesOf(ctx, userID)
	return int(n), err
}

func (d deviceStore) RevokedDevicesOf(ctx context.Context, userIDs []uuid.UUID) ([]devices.Device, error) {
	return toDevices(d.q(ctx).RevokedDevicesOf(ctx, userIDs))
}

// toDevices are the rows a device query answered, or its error.
func toDevices(rows []gen.EncryptionDevice, err error) ([]devices.Device, error) {
	if err != nil {
		return nil, err
	}
	out := make([]devices.Device, len(rows))
	for i, r := range rows {
		out[i] = toDevice(r)
	}
	return out, nil
}

func (d deviceStore) DevicesByID(ctx context.Context, ids []uuid.UUID) ([]devices.Device, error) {
	return toDevices(d.q(ctx).DevicesByID(ctx, ids))
}

func (d deviceStore) RevokeDevice(ctx context.Context, id uuid.UUID, at time.Time, revocation []byte) error {
	return d.inTx(ctx, func(ctx context.Context, s *Store) error {
		if err := s.q(ctx).RevokeDevice(ctx, gen.RevokeDeviceParams{ID: id, RevokedAt: &at, Revocation: revocation}); err != nil {
			return err
		}
		return s.dropDeviceData(ctx, []uuid.UUID{id})
	})
}

func (d deviceStore) AddKeyPackages(ctx context.Context, deviceID uuid.UUID, packages [][]byte, lastResort []byte, at time.Time) error {
	return d.inTx(ctx, func(ctx context.Context, s *Store) error {
		for _, kp := range packages {
			if err := s.q(ctx).AddKeyPackage(ctx, gen.AddKeyPackageParams{ID: uuid.NewV7(), DeviceID: deviceID, Data: kp, CreatedAt: at}); err != nil {
				return err
			}
		}
		if lastResort == nil {
			return nil
		}
		if err := s.q(ctx).DeleteLastResort(ctx, deviceID); err != nil {
			return err
		}
		return s.q(ctx).AddKeyPackage(ctx, gen.AddKeyPackageParams{ID: uuid.NewV7(), DeviceID: deviceID, Data: lastResort, LastResort: true, CreatedAt: at})
	})
}

func (d deviceStore) CountKeyPackages(ctx context.Context, deviceID uuid.UUID) (int, error) {
	n, err := d.q(ctx).CountKeyPackages(ctx, deviceID)
	return int(n), err
}

// ClaimKeyPackage implements devices.Store. A one-time KeyPackage is
// deleted as it is handed out, so two claims at once never get the same
// one; the one that lost the race tries the next while any is left, and
// every lost race means another claim took one, so it ends. The last
// resort, which stays, comes only after them.
func (d deviceStore) ClaimKeyPackage(ctx context.Context, deviceID uuid.UUID) ([]byte, error) {
	for {
		taken, err := d.q(ctx).ClaimOneTimeKeyPackage(ctx, deviceID)
		if err != nil {
			return nil, err
		}
		if len(taken) > 0 {
			return taken[0], nil
		}
		left, err := d.q(ctx).CountKeyPackages(ctx, deviceID)
		if err != nil {
			return nil, err
		}
		if left == 0 {
			break
		}
	}
	last, err := d.q(ctx).LastResortKeyPackage(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	if len(last) == 0 {
		return nil, encryption.ErrNotFound
	}
	return last[0], nil
}

func (d deviceStore) GroupsOf(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	return d.q(ctx).GroupsOf(ctx, userID)
}
