// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push

import (
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
)

// SubscriptionInput is a subscription as the browser gives it
// (PushSubscription.toJSON): the keys in base64url.
type SubscriptionInput struct {
	Endpoint, P256dh, Auth string
	// Withdraws is delivery.Subscription's.
	Withdraws bool
}

// Limits of push subscriptions.
const (
	maxSubscriptions = 10
	maxEndpoint      = 2048
	authSecretSize   = 16
)

// SetPush turns web push to the caller on or off; their subscriptions
// stay either way.
func (s *Service) SetPush(ctx context.Context, on bool) error {
	if on && s.Push == nil {
		return fmt.Errorf("%w: push: this server sends no web push", delivery.ErrConflict)
	}
	return s.Change(ctx, func(c *delivery.Choice) error {
		c.Push = on
		return nil
	})
}

// SetPushDelay chooses how long a notification may stay unread while the
// caller uses Aiyori before it is pushed to all their browsers.
func (s *Service) SetPushDelay(ctx context.Context, d time.Duration) error {
	return s.Change(ctx, func(c *delivery.Choice) error {
		c.PushDelay = d
		return nil
	})
}

// Subscribe stores a browser's subscription of the caller, or renews it
// when its endpoint is known. An endpoint is a capability: one another
// account holds is ErrConflict rather than moved, so knowing it takes
// nobody's pushes over; a browser now used by another person subscribes
// afresh. A person keeps maxSubscriptions; the one
// renewed longest ago goes for another.
func (s *Service) Subscribe(ctx context.Context, in SubscriptionInput) (delivery.Subscription, error) {
	me, err := delivery.Caller(ctx)
	if err != nil {
		return delivery.Subscription{}, err
	}
	if s.Push == nil {
		return delivery.Subscription{}, fmt.Errorf("%w: push: this server sends no web push", delivery.ErrConflict)
	}
	sub, err := in.check()
	if err != nil {
		return delivery.Subscription{}, err
	}
	sub.ID, sub.UserID, sub.CreatedAt = uuid.NewV7(), me, s.Now()
	var saved delivery.Subscription
	err = s.Store.InTx(ctx, func(ctx context.Context, tx delivery.Store) error {
		if saved, err = tx.SavePushSubscription(ctx, sub, maxSubscriptions); err != nil {
			return err
		}
		return tx.Emit(ctx, delivery.SettingsChanged(me))
	})
	return saved, err
}

// check validates what the browser gave: an https endpoint, a P-256
// public key and a 16-byte secret.
func (in SubscriptionInput) check() (delivery.Subscription, error) {
	u, err := url.Parse(in.Endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || len(in.Endpoint) > maxEndpoint ||
		u.Port() != "" && u.Port() != "443" {
		return delivery.Subscription{}, fmt.Errorf("%w: endpoint: an https URL of a push service, on port 443", delivery.ErrInvalidInput)
	}
	// One endpoint is stored one way, so its renewal finds it.
	u.Host = strings.TrimSuffix(u.Host, ":443")
	key, err := decode64(in.P256dh)
	if err == nil {
		_, err = ecdh.P256().NewPublicKey(key)
	}
	if err != nil {
		return delivery.Subscription{}, fmt.Errorf("%w: keys.p256dh: a P-256 public key in base64url", delivery.ErrInvalidInput)
	}
	auth, err := decode64(in.Auth)
	if err != nil || len(auth) != authSecretSize {
		return delivery.Subscription{}, fmt.Errorf("%w: keys.auth: 16 bytes in base64url", delivery.ErrInvalidInput)
	}
	return delivery.Subscription{Endpoint: u.String(), P256dh: key, Auth: auth, Withdraws: in.Withdraws}, nil
}

// decode64 reads base64url with or without padding, as browsers differ.
func decode64(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

// Subscriptions lists the caller's, newest renewal first.
func (s *Service) Subscriptions(ctx context.Context) ([]delivery.Subscription, error) {
	me, err := delivery.Caller(ctx)
	if err != nil {
		return nil, err
	}
	return s.Store.PushSubscriptionsOf(ctx, me)
}

// Unsubscribe removes one of the caller's subscriptions; someone else's
// id answers delivery.ErrNotFound.
func (s *Service) Unsubscribe(ctx context.Context, id uuid.UUID) error {
	me, err := delivery.Caller(ctx)
	if err != nil {
		return err
	}
	return s.Store.InTx(ctx, func(ctx context.Context, tx delivery.Store) error {
		if err := tx.DeletePushSubscription(ctx, me, id); err != nil {
			return err
		}
		return tx.Emit(ctx, delivery.SettingsChanged(me))
	})
}
