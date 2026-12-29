// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package mlsgroups is the MLS delivery service of an encrypted channel
// (RFC 9420 section 16; docs/adr/0006-end-to-end-encryption.md): the
// group's epoch, which only one commit at a time moves on, the commits in
// their order, the latest GroupInfo for a device that joins by external
// commit, and the welcomes waiting for devices. It parses no MLS message:
// the committing browser names the devices its commit adds and removes,
// and the server holds those names to the channel's members and their
// devices. Members' browsers check every commit against the roster
// themselves, as the server is not trusted with more than ordering. A
// commit no browser can apply is skipped (Skip): the group goes back to
// the epoch it was made from. A group that cannot go on is replaced by a
// member's reset (Reset), the channel's next generation.
package mlsgroups

import (
	"context"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/account"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
)

// Limits of what a group keeps.
const (
	// MaxMessage bounds a commit, a GroupInfo and a welcome; a group of 500
	// with the ratchet tree stays well within.
	MaxMessage = 1 << 20
	// MaxCommitPage is the most commits one page lists.
	MaxCommitPage = 100
	// MaxCommitPageBytes bounds the commits and GroupInfos of one page, but
	// for its first commit: a page of the largest would be 200 MiB.
	MaxCommitPageBytes = 4 << 20
	// KeptGeneration is how long after a reset the generation it left keeps
	// its commits, at most until the next reset: the members' browsers that
	// were behind catch up to open its messages. A commit after it deletes
	// them.
	KeptGeneration = 30 * 24 * time.Hour
)

// Group is an encrypted channel's MLS group as the server orders it.
type Group struct {
	ChannelID uuid.UUID
	// Generation counts the channel's groups: a member's reset starts the
	// next, a new MLS group whose id GroupID names.
	Generation int32
	// Epoch is the current epoch: the next commit must be made from it.
	Epoch int64
	// GroupInfo is the current epoch's, with the ratchet tree and the
	// external public key, for a device that joins by itself.
	GroupInfo []byte
	// InitialGroupInfo is the GroupInfo the generation started with at
	// epoch 0, which a skip back to epoch 0 restores.
	InitialGroupInfo []byte
	// StartedBy is the member whose reset started the generation; nil for
	// the first.
	StartedBy *uuid.UUID
	StartedAt time.Time
	UpdatedAt time.Time
}

// Seat is a device in a group, with its owner and whether it is revoked.
type Seat struct {
	DeviceID uuid.UUID
	UserID   uuid.UUID
	Revoked  bool
}

// Commit is one commit of a generation, made from Epoch by UserID's
// DeviceID, which moved the group to Epoch+1 with GroupInfo and seated
// Added and unseated Removed (Added is empty for a seated device's
// external rejoin); a skip reverses them.
type Commit struct {
	ChannelID  uuid.UUID
	Generation int32
	Epoch      int64
	UserID     uuid.UUID
	DeviceID   uuid.UUID
	Data       []byte
	GroupInfo  []byte
	Added      []uuid.UUID
	Removed    []uuid.UUID
	External   bool
	CreatedAt  time.Time
}

// Welcome is a welcome waiting for a device, into Epoch: the epoch the
// welcoming commit leads to.
type Welcome struct {
	ID        uuid.UUID
	ChannelID uuid.UUID
	DeviceID  uuid.UUID
	Epoch     int64
	Data      []byte
	CreatedAt time.Time
}

// Skip is a commit members' browsers could not apply and skipped: made
// from Epoch of Generation by UserID's DeviceID; ReportedBy's report from
// ReportedByDevice completed the quorum.
type Skip struct {
	ID               uuid.UUID
	ChannelID        uuid.UUID
	Generation       int32
	Epoch            int64
	UserID           uuid.UUID
	DeviceID         uuid.UUID
	ReportedBy       uuid.UUID
	ReportedByDevice uuid.UUID
	CreatedAt        time.Time
}

// Report is a member's report of a commit their browser could not apply:
// made from Epoch of Generation by UserID's DeviceID, reported by
// ReportedBy from ReportedByDevice.
type Report struct {
	ChannelID        uuid.UUID
	Generation       int32
	Epoch            int64
	UserID           uuid.UUID
	DeviceID         uuid.UUID
	ReportedBy       uuid.UUID
	ReportedByDevice uuid.UUID
	CreatedAt        time.Time
}

// Store keeps the groups.
type Store interface {
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	encryption.Emitter

	Group(ctx context.Context, channelID uuid.UUID) (Group, error)
	GroupForUpdate(ctx context.Context, channelID uuid.UUID) (Group, error)
	// GroupForShare holds the group until the transaction ends: a commit
	// (GroupForUpdate) waits.
	GroupForShare(ctx context.Context, channelID uuid.UUID) (Group, error)
	// InsertGroup is ErrConflict when the channel has one.
	InsertGroup(ctx context.Context, g Group) error
	SetGroup(ctx context.Context, g Group) error
	Seats(ctx context.Context, channelID uuid.UUID) ([]Seat, error)
	AddSeats(ctx context.Context, channelID uuid.UUID, deviceIDs []uuid.UUID) error
	RemoveSeats(ctx context.Context, channelID uuid.UUID, deviceIDs []uuid.UUID) error
	InsertCommit(ctx context.Context, c Commit) error
	// CommitsSince are the generation's commits made from epoch on, in
	// order: at most limit and MaxCommitPageBytes of them, but always the
	// first.
	CommitsSince(ctx context.Context, channelID uuid.UUID, generation int32, epoch int64, limit int) ([]Commit, error)
	// CommitChanges are all the generation's commits made from epoch on, in
	// order, without their Data and GroupInfo.
	CommitChanges(ctx context.Context, channelID uuid.UUID, generation int32, epoch int64) ([]Commit, error)
	// DeleteCommitsFrom deletes the generation's commits made from epoch on.
	DeleteCommitsFrom(ctx context.Context, channelID uuid.UUID, generation int32, epoch int64) error
	// DeleteCommitsBefore deletes the commits of the generations before
	// generation.
	DeleteCommitsBefore(ctx context.Context, channelID uuid.UUID, generation int32) error
	InsertWelcome(ctx context.Context, w Welcome) error
	WelcomesOf(ctx context.Context, deviceID uuid.UUID) ([]Welcome, error)
	DeleteWelcome(ctx context.Context, deviceID, id uuid.UUID) error
	// DeleteWelcomesAfter deletes the channel's welcomes into an epoch
	// after epoch: those of the commits made from epoch on.
	DeleteWelcomesAfter(ctx context.Context, channelID uuid.UUID, epoch int64) error
	// InsertReport keeps a member's report of a commit; a second one of the
	// same member and commit changes nothing.
	InsertReport(ctx context.Context, r Report) error
	// Reporters are the members who reported the commit made from epoch of
	// the generation.
	Reporters(ctx context.Context, channelID uuid.UUID, generation int32, epoch int64) ([]uuid.UUID, error)
	// DeleteReportsFrom deletes the reports of the generation's commits
	// made from epoch on.
	DeleteReportsFrom(ctx context.Context, channelID uuid.UUID, generation int32, epoch int64) error
	// HasReports reports whether a commit of the generation is reported.
	HasReports(ctx context.Context, channelID uuid.UUID, generation int32) (bool, error)
	InsertSkip(ctx context.Context, s Skip) error
	// Skips are a generation's skipped commits, newest first, at most limit.
	Skips(ctx context.Context, channelID uuid.UUID, generation int32, limit int) ([]Skip, error)
	// CountSkipsOf counts the skips since then of commits userID posted
	// in the channel, in any generation.
	CountSkipsOf(ctx context.Context, channelID, userID uuid.UUID, since time.Time) (int, error)
}

// Limiters are the keyed limiters of the part; a nil one is unlimited
// (tests).
type Limiters struct {
	// Claims bounds KeyPackage claims per claimer and device.
	Claims encryption.Limiter
	// Skips bounds reports per member.
	Skips encryption.Limiter
	// Reports bounds a member's reports of one poster's commits in a
	// channel (MaxReportsOfPoster within SkipWindow).
	Reports encryption.Limiter
	// Resets bounds resets per channel, MemberResets per member and channel.
	Resets, MemberResets encryption.Limiter
}

// Service is the groups part.
type Service struct {
	store   Store
	chats   encryption.Chats
	devices *devices.Service
	account *account.Service
	audit   encryption.Audit
	limits  Limiters
	now     func() time.Time
}

// New returns the part on its store, chat, the devices and account
// parts, the audit log and its limiters.
func New(store Store, chats encryption.Chats, d *devices.Service, a *account.Service, au encryption.Audit, limits Limiters, now func() time.Time) *Service {
	for _, l := range []*encryption.Limiter{&limits.Claims, &limits.Skips, &limits.Reports, &limits.Resets, &limits.MemberResets} {
		if *l == nil {
			*l = encryption.Unlimited{}
		}
	}
	return &Service{store: store, chats: chats, devices: d, account: a, audit: au, limits: limits, now: now}
}

// strays are the seats whose device is revoked or whose owner is no
// member of the channel any more: the members remove them before they
// write again.
func strays(seats []Seat, members []uuid.UUID) []uuid.UUID {
	var out []uuid.UUID
	for _, s := range seats {
		if s.Revoked || !slices.Contains(members, s.UserID) {
			out = append(out, s.DeviceID)
		}
	}
	return out
}

// Admits implements chat.Epochs: a message encrypted in epoch may be
// posted only in the group's current epoch, and not while a stray device
// is in the group. then stores it under a share lock on the group, so a
// commit waits until the message is in. It checks no caller; chat checked
// the author.
func (s *Service) Admits(ctx context.Context, channelID uuid.UUID, epoch int64, then func(ctx context.Context, generation int32) error) error {
	members, err := s.chats.MemberIDs(ctx, channelID)
	if err != nil {
		return err
	}
	return s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		g, err := tx.GroupForShare(ctx, channelID)
		if err != nil {
			return stale(err)
		}
		if g.Epoch != epoch {
			return stale(nil)
		}
		seats, err := tx.Seats(ctx, channelID)
		if err != nil {
			return err
		}
		if len(strays(seats, members)) > 0 {
			return stale(nil)
		}
		return then(ctx, g.Generation)
	})
}

// SeatKey implements chat.SeatKeys: the signature key of a person's device
// that is in the channel's group and not revoked.
func (s *Service) SeatKey(ctx context.Context, channelID, userID, deviceID uuid.UUID) ([]byte, error) {
	seats, err := s.store.Seats(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(seats, func(seat Seat) bool { return seat.DeviceID == deviceID && seat.UserID == userID && !seat.Revoked }) {
		return nil, chat.ErrNotFound
	}
	active, err := s.devices.Active(ctx, []uuid.UUID{userID})
	if err != nil {
		return nil, err
	}
	n := slices.IndexFunc(active, func(d devices.Device) bool { return d.ID == deviceID })
	if n < 0 {
		return nil, chat.ErrNotFound
	}
	return active[n].SignatureKey, nil
}

// allow asks a limiter for key; ErrRateLimited names what when it refuses.
func allow(ctx context.Context, l encryption.Limiter, key, what string) error {
	ok, _, err := l.Allow(ctx, key)
	if err != nil {
		return fmt.Errorf("ask the limiter: %w", err)
	}
	if !ok {
		return fmt.Errorf("%w: %s", encryption.ErrRateLimited, what)
	}
	return nil
}
