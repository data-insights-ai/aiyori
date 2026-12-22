// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
)

// Kernel is what identity's parts in sub-packages
// (internal/identity/<part>) build on: the one store with its
// transactions, so their steps share identity's, and the checks every
// part of the service shares. Only those parts use it (internal/checks);
// everyone else calls the services.
type Kernel struct{ s *Service }

// Kernel returns the service's shared parts.
func (s *Service) Kernel() Kernel { return Kernel{s} }

// Settings are the core's settings: lifetimes, bounds, scopes, the
// public URL.
func (k Kernel) Settings() Settings { return k.s.settings }

// Passkeys verifies the passkey ceremonies.
func (k Kernel) Passkeys() Authenticator { return k.s.passkeys }

// Ceremonies keeps the passkey ceremonies between their two steps.
func (k Kernel) Ceremonies() Ceremonies { return k.s.ceremonies }

// AllowStart takes one start of a sign-in, registration or sign-on from
// the limit of its client prefix and, unless it is bound to an
// invitation, from the backstop of all starts (WithStartLimits), before
// the start keeps its state. The prefix is checked first, so the starts
// it refuses do not use up the backstop.
func (k Kernel) AllowStart(ctx context.Context, bound bool) error {
	if err := Allow(ctx, k.s.startsPerPrefix, "prefix:"+ClientKey(ctx)); err != nil {
		return err
	}
	if bound {
		return nil
	}
	return Allow(ctx, k.s.startsInAll, "all")
}

// Channels answers which channels an account can read, for a key limited
// to channels; nil where keys cannot be limited.
func (k Kernel) Channels() Channels { return k.s.channels }

// Store is the service's one store.
func (k Kernel) Store() Store { return k.s.store }

// Now is the service's clock.
func (k Kernel) Now() time.Time { return k.s.now() }

// LiveSessions are the account's sessions in store that still sign in, most
// recently used first: not revoked, expired or idle too long
// (Service.live).
func (k Kernel) LiveSessions(ctx context.Context, store Store, userID uuid.UUID) ([]Session, error) {
	now := k.Now()
	return store.SessionsOfUser(ctx, userID, now, now.Add(-k.Settings().IdleTimeout))
}

// Random is where tokens and handles come from.
func (k Kernel) Random() io.Reader { return k.s.random }

// Demo reports demo mode (WithDemo).
func (k Kernel) Demo() bool { return k.s.Demo() }

// DemoSettings are demo mode's settings (WithDemo); zero outside it.
func (k Kernel) DemoSettings() DemoSettings {
	if k.s.demo == nil {
		return DemoSettings{}
	}
	return *k.s.demo
}

// RefuseInDemo refuses, in demo mode, what would send a visitor's data out
// of the demo or outlive the visit.
func (k Kernel) RefuseInDemo(what string) error { return k.s.refuseInDemo(what) }

// RefuseDemoAccount keeps a demo account disabled outside demo mode
// (ErrForbidden).
func (k Kernel) RefuseDemoAccount(ctx context.Context, userID uuid.UUID) error {
	return k.s.refuseDemoAccount(ctx, userID)
}

// Record notes an action of p after it committed.
func (k Kernel) Record(ctx context.Context, p Principal, action audit.Action, target string, details map[string]string) {
	k.s.record(ctx, p, action, target, details)
}

// Audit records an entry that names no actor (a failed sign-in).
func (k Kernel) Audit(ctx context.Context, e audit.Entry) { k.s.audit.Record(ctx, e) }

// AccessEnded runs the hook of ended access (WithAccessEnded) after the
// commit.
func (k Kernel) AccessEnded(ctx context.Context, userID uuid.UUID) { k.s.accessEnded(ctx, userID) }

// SessionsEnded runs the hook of ended sessions (WithSessionsEnded) after
// the commit.
func (k Kernel) SessionsEnded(ctx context.Context, userID uuid.UUID) { k.s.sessionsEnded(ctx, userID) }

// KeyRevoked runs the hook of revoked keys (WithKeyRevoked) for owner.
func (k Kernel) KeyRevoked(ctx context.Context, owner uuid.UUID) { k.s.keyRevoked(ctx, owner) }

// DropAvatar deletes an account's avatar files, the sign-on picture's
// too unless keepSignOn.
func (k Kernel) DropAvatar(ctx context.Context, userID uuid.UUID, keepSignOn bool) error {
	return k.s.dropAvatar(ctx, userID, keepSignOn)
}

// RequireAdmin is the caller, if it acts as an admin.
func (Kernel) RequireAdmin(ctx context.Context) (Principal, error) { return requireAdmin(ctx) }

// RequireSession is the caller, if it is a browser session, not a key.
func (Kernel) RequireSession(ctx context.Context) (Principal, error) { return requireSession(ctx) }

// RequireAdminSession is RequireAdmin from a browser session.
func (k Kernel) RequireAdminSession(ctx context.Context) (Principal, error) {
	return k.s.requireAdminSession(ctx)
}

// RequireFreshSession is RequireSession signed in within FreshSession: what
// creates a credential or changes who gets in (ErrSignInAgain otherwise).
func (k Kernel) RequireFreshSession(ctx context.Context) (Principal, error) {
	p, err := requireSession(ctx)
	if err != nil {
		return Principal{}, err
	}
	return p, k.s.fresh(p)
}

// RequireFreshAdminSession is RequireAdminSession signed in within
// FreshSession.
func (k Kernel) RequireFreshAdminSession(ctx context.Context) (Principal, error) {
	p, err := k.s.requireAdminSession(ctx)
	if err != nil {
		return Principal{}, err
	}
	return p, k.s.fresh(p)
}

// Fresh refuses p unless it is a browser session signed in within
// FreshSession (ErrSignInAgain).
func (k Kernel) Fresh(p Principal) error { return k.s.fresh(p) }

// AccountMail is the port that mails a recovery link to an account's
// address; nil when no module implements it (no mail server).
func (k Kernel) AccountMail() AccountMail { return k.s.accountMail }

// InTxAs runs fn in a transaction of k's store with the store as a part's
// own port S, which the store implements beside Store; a store that does
// not is an error.
func InTxAs[S any](ctx context.Context, k Kernel, fn func(ctx context.Context, tx S) error) error {
	return k.s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		own, ok := tx.(S)
		if !ok {
			return fmt.Errorf("identity: the store %T does not implement %v", tx, reflect.TypeFor[S]())
		}
		return fn(ctx, own)
	})
}

// noAudit records nothing, for a service built without WithAudit.
type noAudit struct{}

func (noAudit) Record(context.Context, audit.Entry) {}

// record notes an action of p after it committed.
func (s *Service) record(ctx context.Context, p Principal, action audit.Action, target string, details map[string]string) {
	s.audit.Record(ctx, audit.Entry{Action: action, Target: target, Actor: p.UserID, KeyID: p.KeyID, Details: details})
}

// UserTarget is an account as an audit target.
func UserTarget(id uuid.UUID) string { return "users/" + id.String() }

// SessionTarget is a session as an audit target.
func SessionTarget(id uuid.UUID) string { return "sessions/" + id.String() }

// KeyDetails names a key's owner, scopes and channels, never its secret.
func KeyDetails(k APIKey) map[string]string {
	d := map[string]string{"owner": k.UserID.String(), "scopes": strings.Join(k.Scopes, ",")}
	if k.Channels != nil {
		ids := make([]string, len(k.Channels))
		for i, id := range k.Channels {
			ids[i] = id.String()
		}
		d["channels"] = strings.Join(ids, ",")
	}
	if k.RunID != nil {
		d["run"] = k.RunID.String()
	}
	return d
}

// KeyTarget is an API key as an audit target.
func KeyTarget(id uuid.UUID) string { return "api-keys/" + id.String() }

// WorkspaceTarget is the workspace's settings and logo.
const WorkspaceTarget = "workspace"

// AvatarSizes are the square sizes in pixels every avatar is stored in.
var AvatarSizes = []int{32, 64, 256}

// AvatarKey is where the avatar shown of userID is kept at size, an
// upload or the sign-on picture.
func AvatarKey(userID uuid.UUID, size int) string {
	return "avatars/" + userID.String() + "/" + strconv.Itoa(size)
}

// SignOnAvatarKey is where the sign-on picture of userID is kept at size,
// also while an upload is shown, so removing that shows it at once.
func SignOnAvatarKey(userID uuid.UUID, size int) string {
	return "avatars/" + userID.String() + "/sign-on/" + strconv.Itoa(size)
}

// Avatars keeps avatar images (WithAvatars); nil keeps none.
func (k Kernel) Avatars() BlobStore { return k.s.avatars }

// dropAvatar deletes an account's avatar files.
func (s *Service) dropAvatar(ctx context.Context, userID uuid.UUID, keepSignOn bool) error {
	if s.avatars == nil {
		return nil
	}
	var errs []error
	for _, size := range AvatarSizes {
		errs = append(errs, s.avatars.Delete(context.WithoutCancel(ctx), AvatarKey(userID, size)))
		if !keepSignOn {
			errs = append(errs, s.avatars.Delete(context.WithoutCancel(ctx), SignOnAvatarKey(userID, size)))
		}
	}
	return errors.Join(errs...)
}

// SessionIDs names ended sessions for the audit log, sorted.
func SessionIDs(ended []Session) string {
	ids := make([]uuid.UUID, len(ended))
	for i, session := range ended {
		ids[i] = session.ID
	}
	return JoinIDs(ids)
}

// JoinIDs joins ids, sorted, with commas, for the audit log.
func JoinIDs(ids []uuid.UUID) string {
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = id.String()
	}
	slices.Sort(s)
	return strings.Join(s, ",")
}

// Seen returns, for a guest, the accounts it may see (those it shares a
// channel with, docs/explanation/guests.md), and nil for everyone else, who sees everyone.
// Without the Channels port a guest sees only itself.
func (k Kernel) Seen(ctx context.Context, p Principal) ([]uuid.UUID, error) { return k.s.seen(ctx, p) }

func (s *Service) seen(ctx context.Context, p Principal) ([]uuid.UUID, error) {
	if !p.Guest() {
		return nil, nil
	}
	if s.channels == nil {
		return []uuid.UUID{p.UserID}, nil
	}
	ids, err := s.channels.CoMembers(ctx, p.UserID)
	if err != nil {
		return nil, fmt.Errorf("co-members: %w", err)
	}
	return slices.Compact(slices.SortedFunc(slices.Values(append(ids, p.UserID)), uuid.UUID.Compare)), nil
}
