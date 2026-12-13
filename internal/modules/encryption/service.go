// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package encryption is the server's side of end-to-end encrypted
// channels (docs/adr/0006-end-to-end-encryption.md): the MLS delivery
// and authentication service. The browser does every piece of
// cryptography; the module keeps what it hands over as opaque bytes:
// people's identity keys and devices, KeyPackages, each channel's group
// with its epoch, commits and welcomes, and each person's encrypted key
// backup. It never holds a private key or a message's text, and parses
// no MLS message. The messages themselves are chat's (chat.Sealed). Its
// parts are account (identity key and backup), devices (devices and
// KeyPackages) and groups (epochs, commits, welcomes); the root holds
// what they share. It reads no other module's tables (README.md).
package encryption

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ModuleName is the module's name: its schema, fragment and tag.
const ModuleName = "encryption"

// The errors of the module; the HTTP adapter maps each to a status.
// Chat's errors pass through as they are.
var (
	// ErrNotFound: it does not exist or is someone else's.
	ErrNotFound = errors.New("encryption: not found")
	// ErrForbidden: the caller may not do this.
	ErrForbidden = errors.New("encryption: not allowed")
	// ErrInvalidInput: a field is malformed.
	ErrInvalidInput = errors.New("encryption: invalid input")
	// ErrConflict: the change clashes with the current state, such as a
	// commit from an epoch the group has left.
	ErrConflict = errors.New("encryption: conflict")
	// ErrFull: a person's backup holds as many entries as it may.
	ErrFull = errors.New("encryption: the backup is full")
	// ErrRateLimited: too many tries in a while.
	ErrRateLimited = errors.New("encryption: too many tries")
)

// Chats is what the module asks chat: the caller's view of a channel
// (permission-checked) and its members (for the delivery service, which
// checks no caller).
type Chats interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	MemberIDs(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error)
}

// Audit records the changes of keys and devices.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Caller is the account a request acts for.
func Caller(ctx context.Context) (identity.Principal, error) { return identity.PrincipalFrom(ctx) }

// Member is the caller as a member of an end-to-end encrypted channel:
// a channel they cannot read is ErrNotFound (chat's), one they only read
// or that is not encrypted ErrForbidden.
func Member(ctx context.Context, chats Chats, channelID uuid.UUID) (identity.Principal, chat.ChannelView, error) {
	p, err := Caller(ctx)
	if err != nil {
		return identity.Principal{}, chat.ChannelView{}, err
	}
	c, err := chats.Channel(ctx, channelID)
	if err != nil {
		return identity.Principal{}, chat.ChannelView{}, err
	}
	if !c.Encrypted {
		return identity.Principal{}, chat.ChannelView{}, fmt.Errorf("%w: the channel is not end-to-end encrypted", ErrForbidden)
	}
	if c.Role == "" {
		return identity.Principal{}, chat.ChannelView{}, fmt.Errorf("%w: only the channel's members", ErrForbidden)
	}
	return p, c, nil
}

// Record audits a change of p on target; details never hold a key.
func Record(ctx context.Context, a Audit, p identity.Principal, action audit.Action, target string, details map[string]string) {
	a.Record(ctx, audit.Entry{Action: action, Target: target, Actor: p.UserID, KeyID: p.KeyID, Details: details})
}

// Bytes checks an opaque value of the browser's: 1 to most bytes.
func Bytes(field string, b []byte, most int) error {
	if len(b) == 0 || len(b) > most {
		return fmt.Errorf("%w: %s: 1 to %d bytes", ErrInvalidInput, field, most)
	}
	return nil
}

// Limiter bounds how often something happens per key (rho-kit's keyed
// limiter through module.Core.LimiterOf).
type Limiter interface {
	Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error)
}

// Unlimited is the Limiter that allows everything, for tests.
type Unlimited struct{}

// Allow implements Limiter.
func (Unlimited) Allow(context.Context, string) (bool, time.Duration, error) { return true, 0, nil }
