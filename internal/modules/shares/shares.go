// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package shares is the shared channels module
// (docs/adr/0018-feature-modules.md,
// docs/explanation/shared-channels.md): a channel of this
// workspace linked with one of another Aiyori workspace, whose messages
// each side relays to the other, signed, through the egress client.
package shares

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// ShareState is where a shared channel stands.
type ShareState string

// The states: an invitation waits for the other side, or the channel is
// shared.
const (
	ShareInvited ShareState = "invited"
	ShareActive  ShareState = "active"
)

// ShareCodeValidity is how long an invitation's code may connect.
const ShareCodeValidity = 7 * 24 * time.Hour

// Share is a channel of this workspace linked with one of another Aiyori
// workspace (docs/explanation/shared-channels.md). Its
// secret is not kept in the clear: the inviting side derives it from the
// service key and SecretSalt, the connecting side keeps it in
// SealedSecret, sealed by Deps.ShareSecrets.
type Share struct {
	ID        uuid.UUID
	ChannelID uuid.UUID
	State     ShareState
	// AccountID is the account the other side's messages are posted as,
	// named after that workspace; zero while invited.
	AccountID    uuid.UUID
	CodeHash     []byte
	ExpiresAt    *time.Time
	SecretSalt   []byte
	SealedSecret []byte
	PeerURL      string
	PeerShareID  uuid.UUID
	PeerName     string
	// PeerProtocolVersion is the protocolVersion the other side named
	// when it connected; 0 when it named none, which means 1.
	PeerProtocolVersion int
	CreatedBy           uuid.UUID
	CreatedAt           time.Time
	ConnectedAt         *time.Time
	// FailedDeliveries counts what the other side did not take in the
	// delivery log (30 days); only when read for its managers.
	FailedDeliveries int
	// WaitingDeliveries counts what waits for the other side to update to
	// a protocolVersion that knows it; only when read for its managers.
	WaitingDeliveries int
}

// IssuedShare is a new invitation with its code, shown only once, and
// the address the other side connects to.
type IssuedShare struct {
	Share
	Code string
	URL  string
}

// AcceptShare is what the side that connects gives: the inviting
// workspace's address and its code.
type AcceptShare struct {
	URL  string
	Code string
}

// ChannelShare returns the channel's share for whoever reads the channel,
// so members see that their messages go to another workspace; false when
// it is not shared, which is no error: every channel asks.
func (s *Service) ChannelShare(ctx context.Context, channelID uuid.UUID) (Share, bool, error) {
	if _, err := s.p.Chat.Channel(ctx, channelID); err != nil {
		return Share{}, false, err
	}
	sh, err := s.p.Store.ShareOfChannel(ctx, channelID)
	if errors.Is(err, ErrNotFound) {
		return Share{}, false, nil
	}
	if err != nil {
		return Share{}, false, err
	}
	sh.FailedDeliveries, sh.WaitingDeliveries, err = s.p.Store.ShareDeliveryCounts(ctx, sh.ID)
	return sh, err == nil, err
}

// Shares lists every share of the workspace, for admins.
func (s *Service) Shares(ctx context.Context) ([]Share, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	return s.p.Store.Shares(ctx)
}

// sharable checks that an admin who reads the channel may share it: a
// channel, not a direct or end-to-end encrypted conversation nor an
// archived one, not shared yet, and not on a demo instance.
func (s *Service) sharable(ctx context.Context, channelID uuid.UUID) (chat.ChannelView, error) {
	if err := s.refuseInDemo(); err != nil {
		return chat.ChannelView{}, err
	}
	if _, err := requireAdmin(ctx); err != nil {
		return chat.ChannelView{}, err
	}
	c, err := s.p.Chat.Channel(ctx, channelID)
	if err != nil {
		return chat.ChannelView{}, err
	}
	switch {
	case c.Kind == chat.KindDirect || c.Encrypted:
		return chat.ChannelView{}, invalid("channelId", "a channel that is not direct or end-to-end encrypted")
	case c.Archived():
		return chat.ChannelView{}, fmt.Errorf("%w: the channel is archived", ErrConflict)
	}
	if _, err := s.p.Store.ShareOfChannel(ctx, channelID); !errors.Is(err, ErrNotFound) {
		return chat.ChannelView{}, errors.Join(fmt.Errorf("%w: the channel is shared already", ErrConflict), err)
	}
	return c, nil
}

// CreateShare invites another workspace into a channel: an admin who
// reads it gets a code, shown once, which that workspace's admin enters
// with this workspace's address within ShareCodeValidity.
func (s *Service) CreateShare(ctx context.Context, channelID uuid.UUID) (IssuedShare, error) {
	if _, err := s.sharable(ctx, channelID); err != nil {
		return IssuedShare{}, err
	}
	p, err := requireAdmin(ctx)
	if err != nil {
		return IssuedShare{}, err
	}
	now := s.now()
	sh := Share{ID: uuid.NewV7(), ChannelID: channelID, State: ShareInvited, CreatedBy: p.UserID, CreatedAt: now}
	expires := now.Add(ShareCodeValidity)
	sh.ExpiresAt = &expires
	code, hash, err := newShareCode(s.p.Random, sh.ID)
	if err != nil {
		return IssuedShare{}, err
	}
	if sh.SecretSalt, err = egress.NewSalt(s.p.Random); err != nil {
		return IssuedShare{}, err
	}
	sh.CodeHash = hash
	if err := s.emit(ctx, channelID, func(ctx context.Context, tx Store) error { return tx.InsertShare(ctx, sh) }); err != nil {
		return IssuedShare{}, err
	}
	s.recordShare(ctx, audit.ChannelShareCreated, sh)
	return IssuedShare{Share: sh, Code: code, URL: strings.TrimRight(s.p.PublicURL, "/")}, nil
}

// DeleteShare ends sharing, for the channel's owners and admins: the other
// side is told (once, best effort), its account leaves the channel and is
// disabled, its messages stay. An invitation that waits is withdrawn.
func (s *Service) DeleteShare(ctx context.Context, channelID uuid.UUID) error {
	if _, err := s.manageChannel(ctx, channelID); err != nil {
		return err
	}
	sh, err := s.p.Store.ShareOfChannel(ctx, channelID)
	if err != nil {
		return err
	}
	if sh.State == ShareActive {
		if secret, err := s.shareSecret(ctx, sh); err == nil {
			s.tellEnded(ctx, sh, secret)
		} // without its secret the share still ends here
	}
	if err := s.endShare(ctx, sh); err != nil {
		return err
	}
	s.recordShare(ctx, audit.ChannelShareEnded, sh)
	return nil
}

// endShare removes the share with its delivery log, forgets the copies
// retention deleted in its channel (no edit comes for them any more) and
// ends its account.
func (s *Service) endShare(ctx context.Context, sh Share) error {
	if err := s.emit(ctx, sh.ChannelID, func(ctx context.Context, tx Store) error { return tx.DeleteShare(ctx, sh.ID) }); err != nil {
		return err
	}
	if err := s.p.Chat.ForgetExpiredOrigins(ctx, sh.ChannelID); err != nil {
		return err
	}
	if sh.AccountID == (uuid.UUID{}) {
		return nil
	}
	var errs []error
	if err := s.p.Chat.DropMember(ctx, sh.ChannelID, sh.AccountID); err != nil && !errors.Is(err, chat.ErrNotFound) {
		errs = append(errs, err)
	}
	if err := s.p.Accounts.DisableIntegrationAccount(asAccount(ctx, sh.CreatedBy), sh.AccountID); err != nil {
		errs = append(errs, fmt.Errorf("disable the share's account: %w", err))
	}
	return errors.Join(errs...)
}

// recordShare notes a change of sh, ids only.
func (s *Service) recordShare(ctx context.Context, action audit.Action, sh Share) {
	details := map[string]string{"channelId": sh.ChannelID.String()}
	if sh.PeerShareID != (uuid.UUID{}) {
		details["peerShareId"] = sh.PeerShareID.String()
	}
	s.record(ctx, action, "channel-shares/"+sh.ID.String(), details)
}

// peerURL accepts the https address of another workspace, without path,
// query or user information: its API is under /api/v1.
func peerURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || len(raw) > maxURL || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", invalid("url", "the https address of an Aiyori workspace, such as https://chat.example.org")
	}
	return "https://" + u.Host, nil
}

// peerName is the other workspace's name as its account shows it.
func peerName(raw string) (string, error) {
	return normalizeText("name", raw, 1, 80)
}
