// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/mlsgroups"
)

// toDevice is a device as anyone may see it; own adds what only its
// owner sees.
func toDevice(d devices.Device, own bool) api.EncryptionDevice {
	out := api.EncryptionDevice{
		Id: types.UUID(d.ID), UserId: types.UUID(d.UserID), SignatureKey: d.SignatureKey, Certificate: d.Certificate, CreatedAt: d.CreatedAt,
	}
	if own {
		out.Name, out.KeyPackages = new(d.Name), new(d.KeyPackages)
	}
	return out
}

func ids(in []types.UUID) []uuid.UUID {
	out := make([]uuid.UUID, len(in))
	for i, id := range in {
		out[i] = uuid.UUID(id)
	}
	return out
}

func apiIDs(in []uuid.UUID) []types.UUID {
	out := make([]types.UUID, len(in))
	for i, id := range in {
		out[i] = types.UUID(id)
	}
	return out
}

// ListMyDevices implements api.EncryptionOperations.
func (h *Handlers) ListMyDevices(ctx context.Context, _ api.ListMyDevicesRequestObject) (api.ListMyDevicesResponseObject, error) {
	list, err := h.devices.Mine(ctx)
	if err != nil {
		return nil, err
	}
	out := api.EncryptionDeviceList{Items: make([]api.EncryptionDevice, len(list))}
	for i, d := range list {
		out.Items[i] = toDevice(d, true)
	}
	return api.ListMyDevices200JSONResponse(out), nil
}

// RegisterDevice implements api.EncryptionOperations.
func (h *Handlers) RegisterDevice(ctx context.Context, r api.RegisterDeviceRequestObject) (api.RegisterDeviceResponseObject, error) {
	d, err := h.devices.Register(ctx, r.Body.Name, r.Body.SignatureKey, r.Body.Certificate)
	if err != nil {
		return nil, err
	}
	return api.RegisterDevice201JSONResponse(toDevice(d, true)), nil
}

// RemoveDevice implements api.EncryptionOperations.
func (h *Handlers) RemoveDevice(ctx context.Context, r api.RemoveDeviceRequestObject) (api.RemoveDeviceResponseObject, error) {
	if err := h.devices.Revoke(ctx, uuid.UUID(r.DeviceId), r.Body.Revocation); err != nil {
		return nil, err
	}
	return api.RemoveDevice204Response{}, nil
}

// AddKeyPackages implements api.EncryptionOperations.
func (h *Handlers) AddKeyPackages(ctx context.Context, r api.AddKeyPackagesRequestObject) (api.AddKeyPackagesResponseObject, error) {
	var lastResort []byte
	if r.Body.LastResort != nil {
		lastResort = *r.Body.LastResort
	}
	n, err := h.devices.AddKeyPackages(ctx, uuid.UUID(r.DeviceId), r.Body.KeyPackages, lastResort)
	if err != nil {
		return nil, err
	}
	return api.AddKeyPackages200JSONResponse{Count: n}, nil
}

// ListWelcomes implements api.EncryptionOperations.
func (h *Handlers) ListWelcomes(ctx context.Context, r api.ListWelcomesRequestObject) (api.ListWelcomesResponseObject, error) {
	list, err := h.groups.Welcomes(ctx, uuid.UUID(r.DeviceId))
	if err != nil {
		return nil, err
	}
	out := api.WelcomeList{Items: make([]api.Welcome, len(list))}
	for i, w := range list {
		out.Items[i] = api.Welcome{Id: types.UUID(w.ID), ChannelId: types.UUID(w.ChannelID), Epoch: w.Epoch, Welcome: w.Data}
	}
	return api.ListWelcomes200JSONResponse(out), nil
}

// DeleteWelcome implements api.EncryptionOperations.
func (h *Handlers) DeleteWelcome(ctx context.Context, r api.DeleteWelcomeRequestObject) (api.DeleteWelcomeResponseObject, error) {
	if err := h.groups.DeleteWelcome(ctx, uuid.UUID(r.DeviceId), uuid.UUID(r.WelcomeId)); err != nil {
		return nil, err
	}
	return api.DeleteWelcome204Response{}, nil
}

// GetEncryptionGroup implements api.EncryptionOperations.
func (h *Handlers) GetEncryptionGroup(ctx context.Context, r api.GetEncryptionGroupRequestObject) (api.GetEncryptionGroupResponseObject, error) {
	roster, err := h.groups.Roster(ctx, uuid.UUID(r.ChannelId))
	if errors.Is(err, mlsgroups.ErrNoGroup) {
		return api.GetEncryptionGroup200JSONResponse{}, nil
	}
	if err != nil {
		return nil, err
	}
	g := roster.Group
	out := api.EncryptionGroup{
		Generation: g.Generation, StartedBy: (*types.UUID)(g.StartedBy), StartedAt: new(g.StartedAt), Epoch: g.Epoch, GroupInfo: g.GroupInfo,
		Strays: apiIDs(roster.Strays), Members: []api.EncryptionMember{}, Revoked: []api.EncryptionDevice{}, Skipped: make([]api.SkippedCommit, len(roster.Skipped)),
		Reported: roster.Reported,
	}
	for i, s := range roster.Skipped {
		out.Skipped[i] = api.SkippedCommit{Epoch: s.Epoch, UserId: types.UUID(s.UserID), DeviceId: types.UUID(s.DeviceID), CreatedAt: s.CreatedAt}
	}
	for _, d := range roster.Revoked {
		ad := toDevice(d, false)
		ad.Revocation = new(d.Revocation)
		out.Revoked = append(out.Revoked, ad)
	}
	for _, m := range roster.Members {
		am := api.EncryptionMember{UserId: types.UUID(m.UserID), Devices: []api.EncryptionDevice{}}
		if m.IdentityKey != nil {
			am.IdentityKey = new(m.IdentityKey)
		}
		for _, d := range m.Devices {
			ad := toDevice(d.Device, false)
			ad.InGroup = new(d.InGroup)
			am.Devices = append(am.Devices, ad)
		}
		out.Members = append(out.Members, am)
	}
	return api.GetEncryptionGroup200JSONResponse{Group: &out}, nil
}

// CreateEncryptionGroup implements api.EncryptionOperations.
func (h *Handlers) CreateEncryptionGroup(ctx context.Context, r api.CreateEncryptionGroupRequestObject) (api.CreateEncryptionGroupResponseObject, error) {
	g, err := h.groups.Create(ctx, uuid.UUID(r.ChannelId), uuid.UUID(r.Body.DeviceId), r.Body.GroupInfo)
	if err != nil {
		return nil, err
	}
	return api.CreateEncryptionGroup201JSONResponse{Epoch: g.Epoch}, nil
}

// ListCommits implements api.EncryptionOperations.
func (h *Handlers) ListCommits(ctx context.Context, r api.ListCommitsRequestObject) (api.ListCommitsResponseObject, error) {
	list, err := h.groups.Commits(ctx, uuid.UUID(r.ChannelId), r.Params.Since, r.Params.Generation)
	if err != nil {
		return nil, err
	}
	out := api.CommitList{Items: make([]api.Commit, len(list))}
	for i, c := range list {
		out.Items[i] = api.Commit{Epoch: c.Epoch, DeviceId: types.UUID(c.DeviceID), Commit: c.Data, GroupInfo: c.GroupInfo, CreatedAt: c.CreatedAt}
	}
	return api.ListCommits200JSONResponse(out), nil
}

// PostCommit implements api.EncryptionOperations.
func (h *Handlers) PostCommit(ctx context.Context, r api.PostCommitRequestObject) (api.PostCommitResponseObject, error) {
	in := mlsgroups.NewCommit{
		DeviceID: uuid.UUID(r.Body.DeviceId), Epoch: r.Body.Epoch, Commit: r.Body.Commit, GroupInfo: r.Body.GroupInfo,
		External: r.Body.External != nil && *r.Body.External,
	}
	if r.Body.Welcome != nil {
		in.Welcome = *r.Body.Welcome
	}
	if r.Body.Added != nil {
		in.Added = ids(*r.Body.Added)
	}
	if r.Body.Removed != nil {
		in.Removed = ids(*r.Body.Removed)
	}
	g, err := h.groups.Commit(ctx, uuid.UUID(r.ChannelId), in)
	if err != nil {
		return nil, err
	}
	return api.PostCommit201JSONResponse{Epoch: g.Epoch}, nil
}

// SkipCommit implements api.EncryptionOperations.
func (h *Handlers) SkipCommit(ctx context.Context, r api.SkipCommitRequestObject) (api.SkipCommitResponseObject, error) {
	g, err := h.groups.Skip(ctx, uuid.UUID(r.ChannelId), r.Epoch, uuid.UUID(r.Body.DeviceId))
	if err != nil {
		return nil, err
	}
	return api.SkipCommit200JSONResponse{Epoch: g.Epoch}, nil
}

// ResetEncryptionGroup implements api.EncryptionOperations.
func (h *Handlers) ResetEncryptionGroup(ctx context.Context, r api.ResetEncryptionGroupRequestObject) (api.ResetEncryptionGroupResponseObject, error) {
	g, err := h.groups.Reset(ctx, uuid.UUID(r.ChannelId), uuid.UUID(r.Body.DeviceId), r.Body.GroupInfo)
	if err != nil {
		return nil, err
	}
	return api.ResetEncryptionGroup201JSONResponse{Epoch: g.Epoch}, nil
}

// ClaimKeyPackages implements api.EncryptionOperations.
func (h *Handlers) ClaimKeyPackages(ctx context.Context, r api.ClaimKeyPackagesRequestObject) (api.ClaimKeyPackagesResponseObject, error) {
	claimed, err := h.groups.ClaimKeyPackages(ctx, uuid.UUID(r.ChannelId), ids(r.Body.DeviceIds))
	if err != nil {
		return nil, err
	}
	var out api.ClaimedKeyPackageList
	out.Items = make([]struct {
		DeviceId   types.UUID `json:"deviceId"`
		KeyPackage []byte     `json:"keyPackage"`
	}, 0, len(claimed))
	for _, id := range r.Body.DeviceIds {
		if kp, ok := claimed[uuid.UUID(id)]; ok {
			out.Items = append(out.Items, struct {
				DeviceId   types.UUID `json:"deviceId"`
				KeyPackage []byte     `json:"keyPackage"`
			}{DeviceId: id, KeyPackage: kp})
		}
	}
	return api.ClaimKeyPackages200JSONResponse(out), nil
}
