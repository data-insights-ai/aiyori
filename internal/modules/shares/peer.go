// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/egress"
)

// The paths of the other side's API that shares call (api/openapi.yaml,
// connectChannelShare and receiveChannelShareEvent).
const (
	connectPath = "/api/v1/channel-shares/connect"
	eventsPath  = "/api/v1/channel-shares/events"
)

// ShareConnect is what the connecting side sends with the code: its
// address, its share's id, its workspace's name and its protocolVersion.
type ShareConnect struct {
	Code    string    `json:"code"`
	URL     string    `json:"url"`
	ShareID uuid.UUID `json:"shareId"`
	Name    string    `json:"name"`
	// ProtocolVersion is the version the connecting side speaks; 0 when
	// it names none (1).
	ProtocolVersion int `json:"protocolVersion,omitzero"`
}

// ShareConnected is the inviting side's answer: its share's id, its
// workspace's name, the channel's name, the signing secret both sides
// use from now on and its protocolVersion.
type ShareConnected struct {
	ShareID         uuid.UUID `json:"shareId"`
	Name            string    `json:"name"`
	ChannelName     string    `json:"channelName"`
	Secret          string    `json:"secret"`
	ProtocolVersion int       `json:"protocolVersion,omitzero"`
}

// AcceptShare connects a channel of this workspace to another
// workspace's invitation: an admin who reads the channel enters that
// workspace's address and code. The call goes out through the egress
// client (public https only, docs/adr/0013-egress.md); the other side's
// account joins the channel. Should this side fail once the other one has
// connected, that one is told that sharing ended. An answer that got lost
// leaves the other side connected alone: the event that ends a share is
// signed with the secret of that answer.
func (s *Service) AcceptShare(ctx context.Context, channelID uuid.UUID, in AcceptShare) (Share, error) {
	if _, err := s.sharable(ctx, channelID); err != nil {
		return Share{}, err
	}
	p, err := requireAdmin(ctx)
	if err != nil {
		return Share{}, err
	}
	base, err := peerURL(in.URL)
	if err != nil {
		return Share{}, err
	}
	if _, ok := shareOfCode(strings.TrimSpace(in.Code)); !ok {
		return Share{}, invalid("code", "the code the other workspace's admin gave")
	}
	w, err := s.p.Workspace.Workspace(ctx)
	if err != nil {
		return Share{}, err
	}
	// The code connects once: a caller who leaves from here on must not
	// leave one side connected alone.
	ctx = context.WithoutCancel(ctx)
	now := s.now()
	sh := Share{ID: uuid.NewV7(), ChannelID: channelID, State: ShareActive, PeerURL: base, CreatedBy: p.UserID, CreatedAt: now, ConnectedAt: &now}
	answer, err := s.connect(ctx, base, ShareConnect{
		Code: strings.TrimSpace(in.Code), URL: strings.TrimRight(s.p.PublicURL, "/"), ShareID: sh.ID, Name: w.Name, ProtocolVersion: connectVersion(),
	})
	if err != nil {
		return Share{}, err
	}
	sh.PeerShareID, sh.PeerProtocolVersion = answer.ShareID, max(answer.ProtocolVersion, 0)
	if sh, err = s.storeAccepted(ctx, sh, answer); err != nil {
		s.tellEnded(ctx, sh, answer.Secret)
		return Share{}, err
	}
	s.recordShare(ctx, audit.ChannelShareConnected, sh)
	return sh, nil
}

// storeAccepted stores the share the other side has connected, with that
// side's account in the channel, or leaves nothing of it here.
func (s *Service) storeAccepted(ctx context.Context, sh Share, answer ShareConnected) (Share, error) {
	name, err := peerName(answer.Name)
	if err != nil {
		return sh, notAiyori()
	}
	sh.PeerName = name
	if sh.SealedSecret, err = s.p.Sealer.Seal(ctx, []byte(answer.Secret), sh.ID.String()); err != nil {
		return sh, err
	}
	account, err := s.p.Accounts.CreateIntegrationAccount(ctx, sh.PeerName)
	if err != nil {
		return sh, err
	}
	sh.AccountID = account.ID
	if err := s.insertAccepted(ctx, sh); err != nil {
		return sh, errors.Join(err, s.dropAccount(ctx, sh.ChannelID, account.ID))
	}
	return sh, nil
}

func (s *Service) insertAccepted(ctx context.Context, sh Share) error {
	if _, err := s.p.Chat.AddMember(ctx, sh.ChannelID, sh.AccountID); err != nil {
		return err
	}
	return s.emit(ctx, sh.ChannelID, func(ctx context.Context, tx Store) error { return tx.InsertShare(ctx, sh) })
}

// notAiyori is an answer that no Aiyori workspace gives.
func notAiyori() error {
	return fmt.Errorf("%w: the other workspace's answer is not one of Aiyori", ErrUnavailable)
}

// connect sends the code to the inviting side and checks that its answer
// names a share and its secret; storeAccepted checks the name.
func (s *Service) connect(ctx context.Context, base string, c ShareConnect) (ShareConnected, error) {
	body, err := json.Marshal(c)
	if err != nil {
		return ShareConnected{}, err
	}
	resp, err := s.p.Sender.Send(ctx, egress.Request{URL: base + connectPath, Body: body, Headers: map[string]string{"Content-Type": "application/json"}})
	switch {
	case errors.Is(err, egress.ErrBlocked):
		return ShareConnected{}, invalid("url", "the egress rules refuse this address")
	case err != nil:
		return ShareConnected{}, fmt.Errorf("%w: the other workspace did not answer", ErrUnavailable)
	case resp.Status >= 400 && resp.Status < 500:
		return ShareConnected{}, invalid("code", "the other workspace refused the code: it is wrong, used or expired")
	case resp.Status != 200:
		return ShareConnected{}, fmt.Errorf("%w: the other workspace answered %d", ErrUnavailable, resp.Status)
	}
	var answer ShareConnected
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return ShareConnected{}, notAiyori()
	}
	if answer.ShareID == (uuid.UUID{}) || !strings.HasPrefix(answer.Secret, "omsec_") || len(answer.Secret) > 128 {
		return ShareConnected{}, notAiyori()
	}
	return answer, nil
}

// VerifyCode checks the code another workspace connects with, the only
// credential of its request (the endpoint's Verify), in constant time: a
// wrong, spent or expired code and an unknown share answer the same
// ErrBadToken.
func (s *Service) VerifyCode(ctx context.Context, code string) error {
	sh, err := s.invitation(ctx, code)
	if err == nil && !egress.TokenMatches(code, sh.CodeHash) {
		err = ErrBadToken
	}
	return err
}

// ConnectShare is the inviting side of AcceptShare, for a code VerifyCode
// accepted; the first connection spends it, so a share no longer waiting
// answers ErrBadToken. The other side's account, named after its
// workspace, joins the channel. When the connecting side cannot be
// answered, or waits no more, the share ends here at once: that side knows
// of none. An answer lost after that shows as deliveries that fail, for an
// admin to stop sharing: that side refuses them as it does a wrong clock
// or an event before it stored the share, so a refusal ends nothing.
func (s *Service) ConnectShare(ctx context.Context, in ShareConnect) (ShareConnected, error) {
	sh, err := s.invitation(ctx, in.Code)
	if err != nil {
		return ShareConnected{}, err
	}
	base, err := peerURL(in.URL)
	if err != nil {
		return ShareConnected{}, err
	}
	name, err := peerName(in.Name)
	if err != nil {
		return ShareConnected{}, err
	}
	if in.ShareID == (uuid.UUID{}) {
		return ShareConnected{}, invalid("shareId", "the connecting side's share")
	}
	by := asAccount(ctx, sh.CreatedBy)
	account, err := s.p.Accounts.CreateIntegrationAccount(by, name)
	if err != nil {
		return ShareConnected{}, err
	}
	now := s.now()
	sh.State, sh.AccountID, sh.PeerURL, sh.PeerShareID, sh.PeerName, sh.ConnectedAt = ShareActive, account.ID, base, in.ShareID, name, &now
	sh.PeerProtocolVersion = max(in.ProtocolVersion, 0)
	if err := s.activate(ctx, sh); err != nil {
		return ShareConnected{}, errors.Join(err, s.p.Accounts.DisableIntegrationAccount(by, account.ID))
	}
	answer, err := s.connectAnswer(ctx, sh)
	if err = cmp.Or(err, ctx.Err()); err != nil {
		ctx = context.WithoutCancel(ctx)
		s.recordPeerShare(ctx, sh, "ended")
		return ShareConnected{}, errors.Join(err, s.endShare(ctx, sh))
	}
	s.recordPeerShare(ctx, sh, "connected")
	return answer, nil
}

// connectAnswer is what the connecting side of sh is told.
func (s *Service) connectAnswer(ctx context.Context, sh Share) (ShareConnected, error) {
	c, err := s.p.Chat.Channel(asAccount(ctx, sh.AccountID), sh.ChannelID)
	if err != nil {
		return ShareConnected{}, err
	}
	w, err := s.p.Workspace.Workspace(ctx)
	if err != nil {
		return ShareConnected{}, err
	}
	return ShareConnected{ShareID: sh.ID, Name: w.Name, ChannelName: c.Name, Secret: s.p.SecretOf(sh.SecretSalt), ProtocolVersion: speaks}, nil
}

// invitation is the share a code names while it waits and has not
// expired; VerifyCode compares the code.
func (s *Service) invitation(ctx context.Context, code string) (Share, error) {
	id, ok := shareOfCode(code)
	if !ok {
		return Share{}, ErrBadToken
	}
	sh, err := s.p.Store.ShareByID(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return Share{}, ErrBadToken
	}
	if err != nil {
		return Share{}, err
	}
	if sh.State != ShareInvited || sh.ExpiresAt == nil || s.now().After(*sh.ExpiresAt) {
		return Share{}, ErrBadToken
	}
	return sh, nil
}

// activate lets the account into the channel and stores the share as
// connected, unless another connection spent the code first.
func (s *Service) activate(ctx context.Context, sh Share) error {
	if err := s.p.Chat.AdmitMember(asAccount(ctx, sh.CreatedBy), sh.ChannelID, sh.AccountID); err != nil {
		return err
	}
	err := s.emit(ctx, sh.ChannelID, func(ctx context.Context, tx Store) error { return tx.ActivateShare(ctx, sh) })
	if errors.Is(err, ErrNotFound) {
		err = ErrBadToken
	}
	if err != nil {
		return errors.Join(err, s.p.Chat.DropMember(ctx, sh.ChannelID, sh.AccountID))
	}
	return nil
}

// shareSecret is the secret both sides sign with: derived on the side
// that invited, opened on the side that connected.
func (s *Service) shareSecret(ctx context.Context, sh Share) (string, error) {
	if sh.SecretSalt != nil {
		return s.p.SecretOf(sh.SecretSalt), nil
	}
	secret, err := s.p.Sealer.Open(ctx, sh.SealedSecret, sh.ID.String())
	if err != nil {
		return "", fmt.Errorf("integrations: open the share's secret: %w", err)
	}
	return string(secret), nil
}

// tellEnded tells the other side, in an event signed with the share's
// secret, that sharing ended, once and without
// waiting for long: should it not hear, its deliveries here fail and
// its managers see it.
func (s *Service) tellEnded(ctx context.Context, sh Share, secret string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_, _ = s.sendSigned(ctx, sh, secret, shareEvent{Type: eventEnded}, uuid.NewV7()) // best effort, said above
}
