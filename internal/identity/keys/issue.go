// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package keys

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/security/v2/apikey"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Issue issues an API key of owner, within its role, by the principal by: a
// person's own, a service account's, or a demo persona's.
func Issue(ctx context.Context, k identity.Kernel, by identity.Principal, owner identity.User, req identity.NewAPIKey) (identity.IssuedAPIKey, error) {
	return issue(ctx, k, issuance{by: by, owner: owner, req: req, kind: ownKey})
}

// IssueRun issues the key of a script's run for its owner, by the owner
// (docs/explanation/agent-tools.md): deleted when the run ends.
func IssueRun(ctx context.Context, k identity.Kernel, owner identity.User, req identity.NewAPIKey, run uuid.UUID) (identity.IssuedAPIKey, error) {
	return issue(ctx, k, issuance{by: identity.Principal{UserID: owner.ID, Role: owner.Role}, owner: owner, req: req, run: run, kind: ownKey})
}

// issuance is one key to issue: by whom, for which owner, as asked, for
// which run (none outside a script's), and of which kind.
type issuance struct {
	by    identity.Principal
	owner identity.User
	req   identity.NewAPIKey
	run   uuid.UUID
	kind  keyKind
	// told writes a notice to the owner with the key, a person's own.
	told bool
}

func issue(ctx context.Context, k identity.Kernel, in issuance) (identity.IssuedAPIKey, error) {
	issued, err := prepare(ctx, k, in)
	if err != nil {
		return identity.IssuedAPIKey{}, err
	}
	notice := identity.Notice{UserID: in.owner.ID, Kind: identity.NoticeAPIKeyCreated, Name: issued.Key.Name}
	err = identity.InTxAs(ctx, k, func(ctx context.Context, tx identity.Store) error {
		if err := stillAllowed(ctx, k, tx, in); err != nil {
			return err
		}
		if err := tx.InsertAPIKey(ctx, issued.Key); err != nil {
			return err
		}
		if in.told {
			if err := k.Notify(ctx, tx, notice); err != nil {
				return err
			}
		}
		return emitChanged(ctx, tx, in.by, in.owner.ID)
	})
	if err != nil {
		return identity.IssuedAPIKey{}, fmt.Errorf("store key: %w", err)
	}
	k.Record(ctx, in.by, audit.APIKeyCreated, identity.KeyTarget(issued.Key.ID), identity.KeyDetails(issued.Key))
	if in.told {
		k.Unsent(ctx, in.by, notice)
	}
	return issued, nil
}

// stillAllowed locks the key's owner until tx ends and checks the account
// as it is now: it is enabled, and its role may carry the scopes. A
// demotion or a disabling revokes the keys it finds, so one stored behind
// it would work again once the rights return; one that comes later waits
// for tx and finds this key.
func stillAllowed(ctx context.Context, k identity.Kernel, tx identity.Store, in issuance) error {
	err := tx.LockUser(ctx, in.owner.ID)
	var owner identity.User
	if err == nil {
		owner, err = tx.UserByID(ctx, in.owner.ID)
	}
	switch {
	case errors.Is(err, identity.ErrNotFound):
		return identity.ErrForbidden
	case err != nil:
		return fmt.Errorf("lock the key's owner: %w", err)
	case owner.Disabled:
		return identity.ErrForbidden
	}
	return checkScopes(k, in.req.Scopes, owner.Role, in.kind)
}

// PrepareConnection checks and generates the key of a provisioning
// connection (docs/explanation/provisioning.md), the one kind of key that carries the provisioning
// scopes, as Issue does otherwise; the caller stores it in its own
// transaction (tx.InsertAPIKey) and records audit.APIKeyCreated after the
// commit.
func PrepareConnection(
	ctx context.Context, k identity.Kernel, by identity.Principal, owner identity.User, req identity.NewAPIKey,
) (identity.IssuedAPIKey, error) {
	return prepare(ctx, k, issuance{by: by, owner: owner, req: req, kind: connectionKey})
}

// keyKind is whom a key is for, which decides the scopes it may carry.
type keyKind int

const (
	// ownKey is a person's or an account's own key, or its run's.
	ownKey keyKind = iota
	// connectionKey is a provisioning connection's, the one kind that
	// carries the provisioning scopes (docs/explanation/provisioning.md).
	connectionKey
)

func prepare(ctx context.Context, k identity.Kernel, in issuance) (identity.IssuedAPIKey, error) {
	by, owner, req := in.by, in.owner, in.req
	name, err := identity.NormalizeName("name", req.Name)
	if err != nil {
		return identity.IssuedAPIKey{}, err
	}
	if err := checkScopes(k, req.Scopes, owner.Role, in.kind); err != nil {
		return identity.IssuedAPIKey{}, err
	}
	channels, err := checkChannels(ctx, k, owner.ID, req.Channels)
	if err != nil {
		return identity.IssuedAPIKey{}, err
	}
	now := k.Now()
	expires, err := lifetime(k, req.ExpiresAt)
	if err != nil {
		return identity.IssuedAPIKey{}, err
	}
	record, token, err := apikey.Generate(apikey.GenerateOptions{
		Prefix: identity.APIKeyPrefix, Scopes: req.Scopes, Owner: owner.ID.String(), ExpiresAt: expires, Now: now,
	})
	if err != nil {
		return identity.IssuedAPIKey{}, fmt.Errorf("generate key: %w", err)
	}
	id, err := uuid.Parse(record.ID)
	if err != nil {
		return identity.IssuedAPIKey{}, fmt.Errorf("generate key: %w", err)
	}
	key := identity.APIKey{
		ID: id, UserID: owner.ID, Name: name, SecretHash: record.Hash[:], Scopes: slices.Sorted(slices.Values(req.Scopes)), Channels: channels,
		CreatedBy: &by.UserID, CreatedAt: now, ExpiresAt: expires,
	}
	if in.run != (uuid.UUID{}) {
		key.RunID = &in.run
	}
	return identity.IssuedAPIKey{Key: key, Token: token.RevealString()}, nil
}

// lifetime is when a key asked to end at expiresAt (nil: the default)
// ends, refused unless in the future and within MaxAPIKeyLifetime.
func lifetime(k identity.Kernel, expiresAt *time.Time) (time.Time, error) {
	now := k.Now()
	expires := now.Add(k.Settings().APIKeyLifetime)
	if expiresAt != nil {
		expires = *expiresAt
	}
	if most := k.Settings().MaxAPIKeyLifetime; !expires.After(now) || expires.Sub(now) > most {
		return time.Time{}, fmt.Errorf("%w: expiresAt: must be in the future and at most %s ahead", identity.ErrInvalidInput, most)
	}
	return expires, nil
}

// CheckGrant checks a grant's scopes and end for an account of role
// before the account exists, so a consent that creates one refuses what
// IssueGrant would refuse without leaving an account behind. A new
// account reads no channel yet, so it takes no channel limit.
func CheckGrant(k identity.Kernel, role identity.Role, req identity.NewAPIKey) error {
	if req.Channels != nil {
		return fmt.Errorf("%w: channels: a new account reads no channel yet; limit a grant of an account that does", identity.ErrInvalidInput)
	}
	if err := checkScopes(k, req.Scopes, role, ownKey); err != nil {
		return err
	}
	_, err := lifetime(k, req.ExpiresAt)
	return err
}

// Revoke revokes one of owner's keys for p. A grant (docs/explanation/mcp-oauth.md) is
// recorded as ended by the person or an admin.
func Revoke(ctx context.Context, k identity.Kernel, p identity.Principal, id, owner uuid.UUID) error {
	key, err := k.Store().APIKeyByID(ctx, id)
	if err != nil && !errors.Is(err, identity.ErrNotFound) {
		return err
	}
	err = identity.InTxAs(ctx, k, func(ctx context.Context, tx identity.Store) error {
		if err := tx.RevokeAPIKey(ctx, id, owner, k.Now()); err != nil {
			return err
		}
		if err := identity.EndGrant(ctx, tx, id, k.Now()); err != nil {
			return err
		}
		return emitChanged(ctx, tx, p, owner)
	})
	if err != nil {
		return err
	}
	if key.ClientID != nil && key.UserID == owner {
		by := "admin"
		if account, err := k.Store().UserByID(ctx, owner); err == nil && account.OwnerID != nil && *account.OwnerID == p.UserID {
			by = "person"
		}
		k.Record(ctx, p, audit.OAuthGrantEnded, identity.KeyTarget(id), map[string]string{"owner": owner.String(), "client": *key.ClientID, "by": by})
	} else {
		k.Record(ctx, p, audit.APIKeyRevoked, identity.KeyTarget(id), map[string]string{"owner": owner.String()})
	}
	k.KeyRevoked(ctx, owner)
	return nil
}

// emitChanged tells the owner's open pages that its keys changed, in tx;
// a key of another account by its manager (a service account's, by an
// admin) tells the admins too, who list them.
func emitChanged(ctx context.Context, tx identity.Store, by identity.Principal, owner uuid.UUID) error {
	if err := tx.Emit(ctx, identity.APIKeysEvent(owner)); err != nil {
		return err
	}
	if by.UserID == owner {
		return nil
	}
	return identity.EmitToAdmins(ctx, tx, identity.APIKeysChanged)
}

// checkScopes accepts known scopes, each once, and only those the owner's
// role may carry (an area's admin scopes only an admin's, the holds' only
// a compliance account's): a key never may more than its owner. The
// provisioning scopes only a connection's key carries (connectionKey).
func checkScopes(k identity.Kernel, scopes []string, role identity.Role, kind keyKind) error {
	if len(scopes) == 0 {
		return fmt.Errorf("%w: scopes: at least one", identity.ErrInvalidInput)
	}
	for i, scope := range scopes {
		switch {
		case !slices.Contains(k.Settings().Scopes, scope):
			return fmt.Errorf("%w: scopes: unknown scope %q", identity.ErrInvalidInput, scope)
		case slices.Contains(scopes[:i], scope):
			return fmt.Errorf("%w: scopes: %q twice", identity.ErrInvalidInput, scope)
		case !k.Settings().MayCarry(scope, role):
			return fmt.Errorf("%w: scopes: an account of role %s may not carry %q", identity.ErrInvalidInput, role, scope)
		case kind != connectionKey && k.Settings().Provisioning(scope):
			return fmt.Errorf("%w: scopes: %q is a provisioning connection's own", identity.ErrInvalidInput, scope)
		}
	}
	return nil
}

// checkChannels accepts no list (the account's full reach) or 1 to
// identity.MaxKeyChannels distinct channels the owner can read, sorted. An empty
// list would be a key that reaches nothing; it is refused, not read as
// "no limit". A channel the owner cannot read gets the same answer as one
// that does not exist.
func checkChannels(ctx context.Context, k identity.Kernel, owner uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	if ids == nil {
		return nil, nil
	}
	out := slices.Compact(slices.SortedFunc(slices.Values(ids), uuid.UUID.Compare))
	switch {
	case len(out) == 0:
		return nil, fmt.Errorf("%w: channels: at least one, or leave the list out", identity.ErrInvalidInput)
	case len(out) != len(ids):
		return nil, fmt.Errorf("%w: channels: a channel twice", identity.ErrInvalidInput)
	case len(out) > identity.MaxKeyChannels:
		return nil, fmt.Errorf("%w: channels: at most %d", identity.ErrInvalidInput, identity.MaxKeyChannels)
	case k.Channels() == nil:
		return nil, fmt.Errorf("%w: channels: keys cannot be limited to channels here", identity.ErrInvalidInput)
	}
	for _, id := range out {
		ok, err := k.Channels().CanRead(ctx, owner, id)
		if err != nil {
			return nil, fmt.Errorf("check channels: %w", err)
		}
		if !ok {
			return nil, fmt.Errorf("%w: channels: %s is no channel the account can read", identity.ErrInvalidInput, id)
		}
	}
	return out, nil
}

// IssueGrant checks and stores an OAuth grant (docs/explanation/mcp-oauth.md) of owner for
// client by the principal by, as Issue does a key: the same scope,
// channel and lifetime rules. Its secret is random and shown to nobody,
// so no key token matches it; the client gets tokens instead. also runs
// in the same transaction (the code of the consent). The caller records
// audit.OAuthConsented.
func IssueGrant(
	ctx context.Context, k identity.Kernel, by identity.Principal, owner identity.User, req identity.NewAPIKey, client string,
	also func(ctx context.Context, tx identity.Store, key identity.APIKey) error,
) (identity.APIKey, error) {
	in := issuance{by: by, owner: owner, req: req, kind: ownKey}
	issued, err := prepare(ctx, k, in)
	if err != nil {
		return identity.APIKey{}, err
	}
	key := issued.Key
	key.ClientID = &client
	err = identity.InTxAs(ctx, k, func(ctx context.Context, tx identity.Store) error {
		if err := stillAllowed(ctx, k, tx, in); err != nil {
			return err
		}
		if err := tx.InsertAPIKey(ctx, key); err != nil {
			return err
		}
		if err := also(ctx, tx, key); err != nil {
			return err
		}
		return emitChanged(ctx, tx, by, owner.ID)
	})
	if err != nil {
		return identity.APIKey{}, fmt.Errorf("store grant: %w", err)
	}
	return key, nil
}

// Changed tells the owner's open pages, and the admins' when someone
// else changed it, that owner's keys changed, in tx.
func Changed(ctx context.Context, tx identity.Store, by identity.Principal, owner uuid.UUID) error {
	return emitChanged(ctx, tx, by, owner)
}
