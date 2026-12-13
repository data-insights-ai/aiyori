// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/account"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/postgres/gen"
)

type accountStore struct{ *Store }

var _ account.Store = accountStore{}

func (a accountStore) InTx(ctx context.Context, fn func(context.Context, account.Store) error) error {
	return a.inTx(ctx, func(ctx context.Context, s *Store) error { return fn(ctx, accountStore{s}) })
}

func (a accountStore) Keys(ctx context.Context, userID uuid.UUID) (account.Keys, error) {
	return a.keys(ctx, userID, a.q(ctx).Keys)
}

// LockKeys implements account.Store: the row stays locked until the
// transaction ends, for update when write, else for share.
func (a accountStore) LockKeys(ctx context.Context, userID uuid.UUID, write bool) (account.Keys, error) {
	if write {
		return a.keys(ctx, userID, a.q(ctx).KeysForUpdate)
	}
	return a.keys(ctx, userID, a.q(ctx).KeysForShare)
}

func (a accountStore) keys(ctx context.Context, userID uuid.UUID, read func(context.Context, uuid.UUID) (gen.EncryptionKey, error)) (account.Keys, error) {
	row, err := read(ctx, userID)
	if err != nil {
		return account.Keys{}, mapErr(err)
	}
	passkeys, err := a.q(ctx).Passkeys(ctx, userID)
	if err != nil {
		return account.Keys{}, err
	}
	k := account.Keys{
		UserID: row.UserID, IdentityKey: row.IdentityKey, Recovery: row.Recovery, Generation: row.Generation,
		UpdatedAt: row.UpdatedAt, RecoveryUpdatedAt: row.RecoveryUpdatedAt, Renewal: row.Renewal,
	}
	for _, p := range passkeys {
		k.Passkeys = append(k.Passkeys, account.Passkey{CredentialID: p.CredentialID, Wrapped: p.Wrapped, Name: p.Name, CreatedAt: p.CreatedAt})
	}
	return k, nil
}

func (a accountStore) IdentityKeys(ctx context.Context, userIDs []uuid.UUID) (map[uuid.UUID][]byte, error) {
	rows, err := a.q(ctx).IdentityKeys(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID][]byte, len(rows))
	for _, r := range rows {
		out[r.UserID] = r.IdentityKey
	}
	return out, nil
}

// SetKeys implements account.Store: a reset drops the passkeys, the
// entries and every device the old identity key certified.
func (a accountStore) SetKeys(ctx context.Context, k account.Keys) error {
	return a.inTx(ctx, func(ctx context.Context, s *Store) error {
		_, err := s.q(ctx).Keys(ctx, k.UserID)
		switch err = mapErr(err); {
		case err == nil:
			if err := s.reset(ctx, k.UserID, k.UpdatedAt); err != nil {
				return err
			}
		case !errors.Is(err, encryption.ErrNotFound):
			return err
		}
		err = s.q(ctx).SaveKeys(ctx, gen.SaveKeysParams{
			UserID: k.UserID, IdentityKey: k.IdentityKey, Recovery: k.Recovery, Generation: k.Generation, UpdatedAt: k.UpdatedAt, RecoveryUpdatedAt: k.RecoveryUpdatedAt,
		})
		if err != nil {
			return err
		}
		for _, p := range k.Passkeys {
			if err := s.q(ctx).SavePasskey(ctx, passkeyRow(k.UserID, p)); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) reset(ctx context.Context, userID uuid.UUID, at time.Time) error {
	if err := s.q(ctx).DeletePasskeys(ctx, userID); err != nil {
		return err
	}
	if err := s.q(ctx).DeleteEntries(ctx, userID); err != nil {
		return err
	}
	ids, err := s.q(ctx).RevokeDevicesOf(ctx, gen.RevokeDevicesOfParams{UserID: userID, RevokedAt: &at})
	if err != nil {
		return err
	}
	return s.dropDeviceData(ctx, ids)
}

// dropDeviceData deletes what revoked devices kept: KeyPackages and the
// welcomes waiting for them.
func (s *Store) dropDeviceData(ctx context.Context, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	if err := s.q(ctx).DeleteKeyPackagesOf(ctx, ids); err != nil {
		return err
	}
	return s.q(ctx).DeleteWelcomesOf(ctx, ids)
}

// StartRenewal implements account.Store.
func (a accountStore) StartRenewal(ctx context.Context, userID, renewal uuid.UUID) error {
	return a.inTx(ctx, func(ctx context.Context, s *Store) error {
		n, err := s.q(ctx).StartRenewal(ctx, gen.StartRenewalParams{UserID: userID, Renewal: &renewal})
		if err != nil {
			return err
		}
		if n == 0 {
			return encryption.ErrNotFound
		}
		return s.q(ctx).DeletePendingEntries(ctx, userID)
	})
}

// Rotate implements account.Store: the new code's wrap and the next
// generation, and the one passkey that opens the new backup key;
// ErrNotFound when generation is not the next or renewal not the one
// started.
func (a accountStore) Rotate(ctx context.Context, userID, renewal uuid.UUID, generation int64, wrapped []byte, pk account.Passkey, at time.Time) error {
	return a.inTx(ctx, func(ctx context.Context, s *Store) error {
		n, err := s.q(ctx).Rotate(ctx, gen.RotateParams{UserID: userID, Recovery: wrapped, RecoveryUpdatedAt: at, Generation: generation, Renewal: renewal})
		if err != nil {
			return mapErr(err)
		}
		if n == 0 {
			return encryption.ErrNotFound
		}
		if err := s.q(ctx).DeletePasskeys(ctx, userID); err != nil {
			return err
		}
		return s.q(ctx).SavePasskey(ctx, passkeyRow(userID, pk))
	})
}

func (a accountStore) RemovePasskey(ctx context.Context, userID uuid.UUID, credentialID []byte) error {
	n, err := a.q(ctx).DeletePasskey(ctx, gen.DeletePasskeyParams{UserID: userID, CredentialID: credentialID})
	if err == nil && n == 0 {
		return encryption.ErrNotFound
	}
	return err
}

// passkeyRow is the row that saves the user's passkey p.
func passkeyRow(userID uuid.UUID, p account.Passkey) gen.SavePasskeyParams {
	return gen.SavePasskeyParams{UserID: userID, CredentialID: p.CredentialID, Wrapped: p.Wrapped, Name: p.Name, CreatedAt: p.CreatedAt}
}

func toEntry(r gen.EncryptionEntry) account.Entry {
	return account.Entry{ID: r.ID, UserID: r.UserID, Generation: r.Generation, Dedupe: r.Dedupe, Data: r.Data, CreatedAt: r.CreatedAt}
}

func (a accountStore) EntryByDedupe(ctx context.Context, userID uuid.UUID, generation int64, dedupe []byte) (account.Entry, error) {
	r, err := a.q(ctx).EntryByDedupe(ctx, gen.EntryByDedupeParams{UserID: userID, Generation: generation, Dedupe: dedupe})
	return toEntry(r), mapErr(err)
}

func (a accountStore) PruneEntries(ctx context.Context, userID uuid.UUID, before int64) (int, error) {
	n, err := a.q(ctx).PruneEntries(ctx, gen.PruneEntriesParams{UserID: userID, Generation: before})
	return int(n), err
}

func (a accountStore) AddPasskey(ctx context.Context, userID uuid.UUID, pk account.Passkey) error {
	return a.q(ctx).SavePasskey(ctx, passkeyRow(userID, pk))
}

func (a accountStore) AppendEntry(ctx context.Context, e account.Entry) error {
	return mapErr(a.q(ctx).AppendEntry(ctx, gen.AppendEntryParams{
		ID: e.ID, UserID: e.UserID, Generation: e.Generation, Dedupe: e.Dedupe, Data: e.Data, CreatedAt: e.CreatedAt,
	}))
}

func (a accountStore) CountEntries(ctx context.Context, userID uuid.UUID, generation int64) (int, error) {
	if generation < 0 {
		n, err := a.q(ctx).CountAllEntries(ctx, userID)
		return int(n), err
	}
	n, err := a.q(ctx).CountEntries(ctx, gen.CountEntriesParams{UserID: userID, Generation: generation})
	return int(n), err
}

func (a accountStore) Entries(ctx context.Context, userID, after uuid.UUID, limit int) ([]account.Entry, error) {
	rows, err := a.q(ctx).Entries(ctx, gen.EntriesParams{UserID: userID, ID: after, Limit: safecast.IntToInt32(min(limit, account.MaxEntryPage))})
	if err != nil {
		return nil, err
	}
	out := make([]account.Entry, len(rows))
	for i, r := range rows {
		out[i] = toEntry(r)
	}
	return out, nil
}

// EraseKeys implements account.Store: the keys, passkeys and entries go;
// the devices are revoked and lose their names.
func (a accountStore) EraseKeys(ctx context.Context, userID uuid.UUID) error {
	return a.inTx(ctx, func(ctx context.Context, s *Store) error {
		if err := s.q(ctx).DeleteKeys(ctx, userID); err != nil {
			return err
		}
		if err := s.q(ctx).DeleteEntries(ctx, userID); err != nil {
			return err
		}
		now := time.Now()
		ids, err := s.q(ctx).ForgetDevicesOf(ctx, gen.ForgetDevicesOfParams{UserID: userID, RevokedAt: &now})
		if err != nil {
			return err
		}
		return s.dropDeviceData(ctx, ids)
	})
}
