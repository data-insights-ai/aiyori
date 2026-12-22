// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the encryption module's operations
// (api/modules/encryption.yaml) and maps its errors. Every key and MLS
// message passes as opaque bytes.
package httpapi

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/account"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/mlsgroups"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Handlers implements api.EncryptionOperations on the module's parts.
type Handlers struct {
	account *account.Service
	devices *devices.Service
	groups  *mlsgroups.Service
}

var _ api.EncryptionOperations = (*Handlers)(nil)

// NewHandlers returns the handlers on the parts.
func NewHandlers(a *account.Service, d *devices.Service, g *mlsgroups.Service) *Handlers {
	return &Handlers{account: a, devices: d, groups: g}
}

// Status maps the module's errors to an HTTP status; false for any other
// error (chat's are chat's adapter's).
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, encryption.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, encryption.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, encryption.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, encryption.ErrConflict):
		return http.StatusConflict, true
	case errors.Is(err, encryption.ErrFull):
		return http.StatusInsufficientStorage, true
	case errors.Is(err, encryption.ErrRateLimited):
		return http.StatusTooManyRequests, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: it names a
// field, a limit or the epoch, never a stored value.
func Detail(err error) bool {
	return errors.Is(err, encryption.ErrInvalidInput) || errors.Is(err, encryption.ErrConflict) ||
		errors.Is(err, encryption.ErrForbidden) || errors.Is(err, encryption.ErrFull)
}

func toKeys(k account.Keys) api.EncryptionKeys {
	out := api.EncryptionKeys{
		IdentityKey: k.IdentityKey, Recovery: k.Recovery, Generation: k.Generation,
		UpdatedAt: k.UpdatedAt, RecoveryUpdatedAt: k.RecoveryUpdatedAt, Passkeys: []api.PasskeyWrap{},
	}
	for _, p := range k.Passkeys {
		out.Passkeys = append(out.Passkeys, api.PasskeyWrap{CredentialId: p.CredentialID, Wrapped: p.Wrapped, Name: &p.Name})
	}
	return out
}

func passkeyOf(p api.PasskeyWrap) account.Passkey {
	pk := account.Passkey{CredentialID: p.CredentialId, Wrapped: p.Wrapped}
	if p.Name != nil {
		pk.Name = *p.Name
	}
	return pk
}

// GetEncryptionKeys implements api.EncryptionOperations.
func (h *Handlers) GetEncryptionKeys(ctx context.Context, _ api.GetEncryptionKeysRequestObject) (api.GetEncryptionKeysResponseObject, error) {
	k, err := h.account.Keys(ctx)
	if errors.Is(err, encryption.ErrNotFound) {
		return api.GetEncryptionKeys200JSONResponse{}, nil
	}
	if err != nil {
		return nil, err
	}
	keys := toKeys(k)
	return api.GetEncryptionKeys200JSONResponse{Keys: &keys}, nil
}

// SetUpEncryptionKeys implements api.EncryptionOperations.
func (h *Handlers) SetUpEncryptionKeys(ctx context.Context, r api.SetUpEncryptionKeysRequestObject) (api.SetUpEncryptionKeysResponseObject, error) {
	firstOnly := r.Body.Reset != nil && !*r.Body.Reset
	k, err := h.account.SetUp(ctx, r.Body.IdentityKey, r.Body.Recovery, passkeyOf(r.Body.Passkey), firstOnly)
	if err != nil {
		return nil, err
	}
	return api.SetUpEncryptionKeys200JSONResponse(toKeys(k)), nil
}

// RenewRecoveryCode implements api.EncryptionOperations.
func (h *Handlers) RenewRecoveryCode(ctx context.Context, r api.RenewRecoveryCodeRequestObject) (api.RenewRecoveryCodeResponseObject, error) {
	pk := passkeyOf(r.Body.Passkey)
	if err := h.account.Rotate(ctx, uuid.UUID(r.Body.Renewal), r.Body.Generation, r.Body.Recovery, pk); err != nil {
		return nil, err
	}
	return api.RenewRecoveryCode200JSONResponse{Generation: r.Body.Generation}, nil
}

// StartBackupRenewal implements api.EncryptionOperations.
func (h *Handlers) StartBackupRenewal(ctx context.Context, _ api.StartBackupRenewalRequestObject) (api.StartBackupRenewalResponseObject, error) {
	renewal, generation, err := h.account.StartRenewal(ctx)
	if err != nil {
		return nil, err
	}
	return api.StartBackupRenewal201JSONResponse{Renewal: types.UUID(renewal), Generation: generation}, nil
}

// RemoveBackupPasskey implements api.EncryptionOperations.
func (h *Handlers) RemoveBackupPasskey(ctx context.Context, r api.RemoveBackupPasskeyRequestObject) (api.RemoveBackupPasskeyResponseObject, error) {
	id, err := base64.RawURLEncoding.DecodeString(r.CredentialId)
	if err != nil {
		return nil, fmt.Errorf("%w: credentialId: base64url without padding", encryption.ErrInvalidInput)
	}
	if err := h.account.RemovePasskey(ctx, id); err != nil {
		return nil, err
	}
	return api.RemoveBackupPasskey204Response{}, nil
}

// PruneBackupEntries implements api.EncryptionOperations.
func (h *Handlers) PruneBackupEntries(ctx context.Context, r api.PruneBackupEntriesRequestObject) (api.PruneBackupEntriesResponseObject, error) {
	n, err := h.account.PruneEntries(ctx, r.Params.Before)
	if err != nil {
		return nil, err
	}
	return api.PruneBackupEntries200JSONResponse{Deleted: n}, nil
}

// AddBackupPasskey implements api.EncryptionOperations.
func (h *Handlers) AddBackupPasskey(ctx context.Context, r api.AddBackupPasskeyRequestObject) (api.AddBackupPasskeyResponseObject, error) {
	if err := h.account.AddPasskey(ctx, passkeyOf(*r.Body)); err != nil {
		return nil, err
	}
	return api.AddBackupPasskey204Response{}, nil
}

// ReportBackupRecovered implements api.EncryptionOperations.
func (h *Handlers) ReportBackupRecovered(ctx context.Context, r api.ReportBackupRecoveredRequestObject) (api.ReportBackupRecoveredResponseObject, error) {
	if err := h.account.Recovered(ctx, string(r.Body.Method)); err != nil {
		return nil, err
	}
	return api.ReportBackupRecovered204Response{}, nil
}

// ListBackupEntries implements api.EncryptionOperations.
func (h *Handlers) ListBackupEntries(ctx context.Context, r api.ListBackupEntriesRequestObject) (api.ListBackupEntriesResponseObject, error) {
	after, err := paging.Cursor(r.Params.Cursor, encryption.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	limit := account.MaxEntryPage
	if r.Params.Limit != nil {
		limit = min(max(*r.Params.Limit, 1), account.MaxEntryPage)
	}
	list, err := h.account.Entries(ctx, after, limit)
	if err != nil {
		return nil, err
	}
	out := api.BackupEntryList{Items: make([]api.BackupEntry, len(list))}
	for i, e := range list {
		out.Items[i] = api.BackupEntry{Id: types.UUID(e.ID), Generation: e.Generation, Data: e.Data, CreatedAt: e.CreatedAt}
	}
	if len(list) == limit {
		out.NextCursor = new(list[len(list)-1].ID.String())
	}
	return api.ListBackupEntries200JSONResponse(out), nil
}

// AddBackupEntry implements api.EncryptionOperations.
func (h *Handlers) AddBackupEntry(ctx context.Context, r api.AddBackupEntryRequestObject) (api.AddBackupEntryResponseObject, error) {
	e, err := h.account.AppendEntry(ctx, r.Body.Data, r.Body.Dedupe, r.Body.Generation, (*uuid.UUID)(r.Body.Renewal))
	if err != nil {
		return nil, err
	}
	return api.AddBackupEntry201JSONResponse{Id: types.UUID(e.ID), Generation: e.Generation, Data: e.Data, CreatedAt: e.CreatedAt}, nil
}
