// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/account"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
)

// Personal is the module's part of the personal data (ADR 0016): whether
// and when the person set up encryption, how many passkeys and backup
// entries they keep, and their devices' names; never a key or an entry,
// which only they can open. The erasure deletes the keys and the backup
// and revokes the devices. StageData: nothing here acts in their name.
func Personal(a *account.Service, d *devices.Service) module.Personal {
	return module.Personal{
		Stage: module.StageData,
		Erase: func(ctx context.Context, e module.Erasure) error { return a.Erase(ctx, e.Person) },
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			out, err := exported(ctx, a, d, me)
			var items []api.ExportedEncryption
			if out.SetUp || len(out.Devices) > 0 {
				items = append(items, out)
			}
			return func(w module.ExportWriter) {
				w.Items("encryption", module.All(items, func(e api.ExportedEncryption) api.ExportedEncryption { return e }))
			}, err
		},
	}
}

func exported(ctx context.Context, a *account.Service, d *devices.Service, me uuid.UUID) (api.ExportedEncryption, error) {
	out := api.ExportedEncryption{Devices: []struct {
		CreatedAt time.Time  `json:"createdAt"`
		Id        types.UUID `json:"id"`
		Name      string     `json:"name"`
	}{}}
	k, entries, err := a.ExportOf(ctx, me)
	switch {
	case errors.Is(err, encryption.ErrNotFound):
	case err != nil:
		return out, err
	default:
		out.SetUp, out.Passkeys, out.BackupEntries = true, len(k.Passkeys), entries
		out.UpdatedAt, out.RecoveryUpdatedAt = new(k.UpdatedAt), new(k.RecoveryUpdatedAt)
	}
	list, err := d.Active(ctx, []uuid.UUID{me})
	for _, dev := range list {
		out.Devices = append(out.Devices, struct {
			CreatedAt time.Time  `json:"createdAt"`
			Id        types.UUID `json:"id"`
			Name      string     `json:"name"`
		}{CreatedAt: dev.CreatedAt, Id: types.UUID(dev.ID), Name: dev.Name})
	}
	return out, err
}
