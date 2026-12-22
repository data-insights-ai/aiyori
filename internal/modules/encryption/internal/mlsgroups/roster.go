// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mlsgroups

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
)

// Roster is what a member's browser needs to keep the group in step with
// the channel: the group, every member with their identity key and
// active devices (whether each sits in the group), the stray devices it
// must remove, and the generation's skipped commits.
type Roster struct {
	Group   Group
	Members []RosterMember
	Strays  []uuid.UUID
	// Skipped are the latest MaxSkipsListed skips of the generation, newest
	// first.
	Skipped []Skip
	// Revoked are the members' devices their owner revoked with a
	// signature, in the group or not: members' browsers check each and
	// keep the revocation, so a later roster that leaves it out changes
	// nothing.
	Revoked []devices.Device
	// Reported is whether a commit of the generation that a member
	// reported still stands, so a member may Reset the group.
	Reported bool
}

// RosterMember is a member of the channel and their keys; IdentityKey is
// nil before they set up encryption.
type RosterMember struct {
	UserID      uuid.UUID
	IdentityKey []byte
	Devices     []RosterDevice
}

// RosterDevice is a member's device and whether it is in the group.
type RosterDevice struct {
	devices.Device
	InGroup bool
}

// ErrNoGroup: the caller's channel has no group yet; its first message
// makes it. It is an ErrNotFound for whoever needs the group.
var ErrNoGroup = fmt.Errorf("%w: no group yet", encryption.ErrNotFound)

// Roster is the channel's group as its members see it; ErrNoGroup before
// the group is made.
func (s *Service) Roster(ctx context.Context, channelID uuid.UUID) (Roster, error) {
	if _, _, err := encryption.Member(ctx, s.chats, channelID); err != nil {
		return Roster{}, err
	}
	g, err := s.store.Group(ctx, channelID)
	if errors.Is(err, encryption.ErrNotFound) {
		return Roster{}, ErrNoGroup
	}
	if err != nil {
		return Roster{}, err
	}
	seats, err := s.store.Seats(ctx, channelID)
	if err != nil {
		return Roster{}, err
	}
	members, err := s.chats.MemberIDs(ctx, channelID)
	if err != nil {
		return Roster{}, err
	}
	keys, err := s.account.IdentityKeys(ctx, members)
	if err != nil {
		return Roster{}, err
	}
	active, err := s.devices.Active(ctx, members)
	if err != nil {
		return Roster{}, err
	}
	r := Roster{Group: g, Strays: strays(seats, members)}
	if r.Skipped, err = s.store.Skips(ctx, channelID, g.Generation, MaxSkipsListed); err != nil {
		return Roster{}, err
	}
	if r.Revoked, err = s.devices.Revoked(ctx, keys); err != nil {
		return Roster{}, err
	}
	if r.Reported, err = s.store.HasReports(ctx, channelID, g.Generation); err != nil {
		return Roster{}, err
	}
	for _, m := range members {
		rm := RosterMember{UserID: m, IdentityKey: keys[m]}
		for _, d := range active {
			if d.UserID == m {
				seated := slices.ContainsFunc(seats, func(s Seat) bool { return s.DeviceID == d.ID })
				rm.Devices = append(rm.Devices, RosterDevice{Device: d, InGroup: seated})
			}
		}
		r.Members = append(r.Members, rm)
	}
	return r, nil
}

// Commits lists the group's commits made from epoch since on, in order,
// at most MaxCommitPage and MaxCommitPageBytes, but always the first, so
// a caller goes on after the last one until none is left; a member's browser catching up reads them. They
// are of the current generation when generation is nil, else of the one
// it names: the current one, or the one a reset left within
// KeptGeneration of the reset (ErrNotFound otherwise).
func (s *Service) Commits(ctx context.Context, channelID uuid.UUID, since int64, generation *int32) ([]Commit, error) {
	if _, _, err := encryption.Member(ctx, s.chats, channelID); err != nil {
		return nil, err
	}
	if since < 0 {
		return nil, fmt.Errorf("%w: since: 0 or more", encryption.ErrInvalidInput)
	}
	g, err := s.store.Group(ctx, channelID)
	if errors.Is(err, encryption.ErrNotFound) && generation == nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	listed := g.Generation
	if generation != nil {
		listed = *generation
	}
	left := listed == g.Generation-1 && s.now().Before(g.StartedAt.Add(KeptGeneration))
	if listed != g.Generation && !left {
		return nil, fmt.Errorf("%w: generation %d", encryption.ErrNotFound, listed)
	}
	return s.store.CommitsSince(ctx, channelID, listed, since, MaxCommitPage)
}

// ClaimKeyPackages hands a member one KeyPackage of each named device, to
// add it: each must be an active device of a member, not in the group.
// A device without any is left out of the answer.
func (s *Service) ClaimKeyPackages(ctx context.Context, channelID uuid.UUID, deviceIDs []uuid.UUID) (map[uuid.UUID][]byte, error) {
	if _, _, err := encryption.Member(ctx, s.chats, channelID); err != nil {
		return nil, err
	}
	if len(deviceIDs) == 0 || len(deviceIDs) > devices.MaxKeyPackageUpload || twice(deviceIDs) {
		return nil, fmt.Errorf("%w: deviceIds: 1 to %d, each once", encryption.ErrInvalidInput, devices.MaxKeyPackageUpload)
	}
	members, err := s.chats.MemberIDs(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if _, err := s.addable(ctx, deviceIDs, members); err != nil {
		return nil, err
	}
	if err := s.mayClaim(ctx, deviceIDs); err != nil {
		return nil, err
	}
	seats, err := s.store.Seats(ctx, channelID)
	if err != nil {
		return nil, err
	}
	for _, id := range deviceIDs {
		if slices.ContainsFunc(seats, func(s Seat) bool { return s.DeviceID == id }) {
			return nil, fmt.Errorf("%w: deviceIds: %s is in the group", encryption.ErrConflict, id)
		}
	}
	return s.devices.Claim(ctx, deviceIDs)
}

// mayClaim bounds how often a member takes a device's KeyPackages, so no
// one empties a device's supply down to its last resort; the limiter keys
// claimer and device.
func (s *Service) mayClaim(ctx context.Context, deviceIDs []uuid.UUID) error {
	p, err := encryption.Caller(ctx)
	if err != nil {
		return err
	}
	for _, id := range deviceIDs {
		if err := allow(ctx, s.limits.Claims, p.UserID.String()+":"+id.String(), "KeyPackages of "+id.String()); err != nil {
			return err
		}
	}
	return nil
}

// Welcomes are the welcomes waiting for one of the caller's devices.
func (s *Service) Welcomes(ctx context.Context, deviceID uuid.UUID) ([]Welcome, error) {
	if _, err := s.devices.Own(ctx, deviceID); err != nil {
		return nil, err
	}
	return s.store.WelcomesOf(ctx, deviceID)
}

// DeleteWelcome drops a welcome the device processed.
func (s *Service) DeleteWelcome(ctx context.Context, deviceID, id uuid.UUID) error {
	if _, err := s.devices.Own(ctx, deviceID); err != nil {
		return err
	}
	return s.store.InTx(ctx, func(ctx context.Context, tx Store) error { return tx.DeleteWelcome(ctx, deviceID, id) })
}
