// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package oauth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A connected tool reads for its owner only when its owner asks (docs/explanation/mcp-oauth.md, Acting for its owner), and only through a handle it sends with
// each such call (identity.OwnerAccessHeader): the id of a request it
// made and the owner granted (RequestOwnerAccess, Decide), or the owner's
// own message to it (Mentioned), which the tool asks with; that is
// granted at once only when the owner chose at consent that their message
// is the yes. Only reading is ever lent; the root's AuthenticateGrant
// reads one handle per call.

// OwnerAccessRequest is what a tool asks its owner for; MessageID, when
// set, is the owner's message to the tool it answers.
type OwnerAccessRequest struct {
	Scopes    []string
	Channels  []uuid.UUID
	Reason    string
	MessageID *uuid.UUID
}

// OwnerAccessView is a request with its grant's client, for the owner
// and the tool.
type OwnerAccessView struct {
	identity.OwnerAccess
	ServiceAccountID uuid.UUID
	Client           ClientSummary
}

// RequestOwnerAccess asks the grant's owner to let it read with their
// memberships: only a grant's access token may ask, for read scopes it
// holds and channels the owner can read, at most MaxWaitingOwnerRequests
// waiting. With a MessageID it answers the owner's message, within
// MentionReading of it: granted at once when the grant has
// OwnerMessageYes, waiting otherwise. The owner of a waiting request gets
// a mail and a realtime event, so a grant makes at most as many a day as
// WithOwnerRequestLimit allows (ErrRateLimited).
func (s *Service) RequestOwnerAccess(ctx context.Context, r OwnerAccessRequest) (OwnerAccessView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return OwnerAccessView{}, err
	}
	if !p.ViaGrant() || p.ReadsFor != (uuid.UUID{}) {
		return OwnerAccessView{}, identity.ErrGrantOnly
	}
	switch err := s.readingOn(ctx); {
	case errors.Is(err, identity.ErrNotFound):
		return OwnerAccessView{}, fmt.Errorf("%w: the workspace lets no connected tool read for its owner", identity.ErrForbidden)
	case err != nil:
		return OwnerAccessView{}, err
	}
	key, account, c, err := s.grantOf(ctx, p.KeyID)
	if err != nil {
		return OwnerAccessView{}, err
	}
	owner := *account.OwnerID
	if err := s.checkLent(ctx, key, owner, r.Scopes, r.Channels); err != nil {
		return OwnerAccessView{}, err
	}
	now := s.kernel.Now()
	a, err := s.asked(ctx, key, owner, r, now)
	if err != nil {
		return OwnerAccessView{}, err
	}
	if a.State == identity.OwnerAccessWaiting {
		if err := identity.Allow(ctx, s.ownerRequests, "grant:"+key.ID.String()); err != nil {
			return OwnerAccessView{}, err
		}
	}
	notice := identity.Notice{UserID: owner, Kind: identity.NoticeOwnerAccessRequested, Name: c.Name}
	if err := s.keepAsked(ctx, a, notice, now); err != nil {
		return OwnerAccessView{}, fmt.Errorf("keep the request: %w", err)
	}
	details := map[string]string{
		"owner": owner.String(), "account": account.ID.String(), "client": c.ID, "scopes": strings.Join(a.Scopes, ","),
		"channels": joinIDs(a.Channels), "reason": a.Reason, "state": string(a.State),
	}
	if a.MessageID != nil {
		details["messageId"] = a.MessageID.String()
	}
	s.kernel.Record(ctx, p, audit.OwnerAccessRequested, ownerAccessTarget(a.ID), details)
	if a.State == identity.OwnerAccessWaiting {
		s.kernel.Unsent(ctx, p, notice)
	}
	return OwnerAccessView{OwnerAccess: a, ServiceAccountID: account.ID, Client: summary(c)}, nil
}

// asked is the request r of key to owner: a new one, or the owner's
// message's offer moving on (answering).
func (s *Service) asked(ctx context.Context, key identity.APIKey, owner uuid.UUID, r OwnerAccessRequest, now time.Time) (identity.OwnerAccess, error) {
	reason := identity.CleanText(r.Reason, 300)
	if reason == "" {
		return identity.OwnerAccess{}, fmt.Errorf("%w: reason: one line of 1 to 300 characters", identity.ErrInvalidInput)
	}
	waiting, err := s.store.WaitingOwnerAccess(ctx, key.ID, now.Add(-OwnerRequestLifetime))
	if err != nil {
		return identity.OwnerAccess{}, err
	}
	if waiting >= MaxWaitingOwnerRequests {
		return identity.OwnerAccess{}, fmt.Errorf("%w: %d requests wait for the owner already", identity.ErrConflict, waiting)
	}
	a := identity.OwnerAccess{
		ID: uuid.NewV7(), KeyID: key.ID, OwnerID: owner, Kind: identity.OwnerAccessAsked, CreatedAt: now, State: identity.OwnerAccessWaiting,
	}
	if r.MessageID != nil {
		if a, err = s.answering(ctx, key, *r.MessageID, r.Scopes, now); err != nil {
			return identity.OwnerAccess{}, err
		}
	}
	a.Scopes, a.Channels, a.Reason = slices.Sorted(slices.Values(r.Scopes)), sortedChannels(r.Channels), reason
	return a, nil
}

// keepAsked stores a, mailing its owner notice while it waits for them.
func (s *Service) keepAsked(ctx context.Context, a identity.OwnerAccess, notice identity.Notice, now time.Time) error {
	return identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		var err error
		if a.Kind == identity.OwnerAccessMention {
			err = tx.MoveOwnerAccess(ctx, a, identity.OwnerAccessOffered, now.Add(-MentionReading))
		} else {
			err = tx.InsertOwnerAccess(ctx, a)
		}
		if err != nil {
			return err
		}
		if a.State == identity.OwnerAccessWaiting {
			if err := s.kernel.Notify(ctx, tx, notice); err != nil {
				return err
			}
		}
		return tx.Emit(ctx, identity.OwnerAccessEvent(a.OwnerID))
	})
}

// readingOn is nil while the workspace lets connected tools read for
// their owner.
func (s *Service) readingOn(ctx context.Context) error {
	w, err := s.store.Workspace(ctx)
	if err != nil {
		return fmt.Errorf("read the workspace: %w", err)
	}
	if !w.MCPOwnerReading {
		return identity.ErrNotFound
	}
	return nil
}

// checkLent accepts read scopes key holds and channels owner can read.
func (s *Service) checkLent(ctx context.Context, key identity.APIKey, owner uuid.UUID, scopes []string, channels []uuid.UUID) error {
	if len(scopes) == 0 {
		return fmt.Errorf("%w: scopes: at least one", identity.ErrInvalidInput)
	}
	for _, scope := range scopes {
		if !identity.IsReadScope(scope) || !slices.Contains(key.Scopes, scope) {
			return fmt.Errorf("%w: scopes: %q is no read scope the grant holds", identity.ErrInvalidInput, scope)
		}
	}
	if channels == nil {
		return nil
	}
	if len(channels) == 0 || len(channels) > identity.MaxKeyChannels || s.kernel.Channels() == nil {
		return fmt.Errorf("%w: channels: 1 to %d, or leave the list out", identity.ErrInvalidInput, identity.MaxKeyChannels)
	}
	for _, id := range channels {
		if key.Channels != nil && !slices.Contains(key.Channels, id) {
			return fmt.Errorf("%w: channels: %s is outside the grant's channels", identity.ErrInvalidInput, id)
		}
		ok, err := s.kernel.Channels().CanRead(ctx, owner, id)
		if err != nil {
			return fmt.Errorf("check channels: %w", err)
		}
		if !ok {
			return fmt.Errorf("%w: channels: %s is no channel the owner can read", identity.ErrInvalidInput, id)
		}
	}
	return nil
}

// grantOf is a live grant with its account, which a person owns, and
// client.
func (s *Service) grantOf(ctx context.Context, keyID uuid.UUID) (identity.APIKey, identity.User, identity.OAuthClient, error) {
	key, err := s.store.APIKeyByID(ctx, keyID)
	if err != nil {
		return identity.APIKey{}, identity.User{}, identity.OAuthClient{}, err
	}
	if key.ClientID == nil || key.Revoked || expired(key.ExpiresAt, s.kernel.Now()) {
		return identity.APIKey{}, identity.User{}, identity.OAuthClient{}, identity.ErrNotFound
	}
	account, err := s.store.UserByID(ctx, key.UserID)
	if err != nil {
		return identity.APIKey{}, identity.User{}, identity.OAuthClient{}, err
	}
	if account.OwnerID == nil {
		return identity.APIKey{}, identity.User{}, identity.OAuthClient{}, identity.ErrNotFound
	}
	c, err := s.store.OAuthClientByID(ctx, *key.ClientID)
	if err != nil {
		return identity.APIKey{}, identity.User{}, identity.OAuthClient{}, err
	}
	return key, account, c, nil
}

// OwnerAccessByID is a request, to the grant that made it or to its owner
// in a browser session; ErrNotFound for anyone else.
func (s *Service) OwnerAccessByID(ctx context.Context, id uuid.UUID) (OwnerAccessView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return OwnerAccessView{}, err
	}
	a, err := s.store.OwnerAccessByID(ctx, id)
	if err != nil {
		return OwnerAccessView{}, err
	}
	mine := (p.ViaGrant() && p.KeyID == a.KeyID) || (!p.ViaKey() && p.UserID == a.OwnerID)
	if !mine || a.State == identity.OwnerAccessOffered {
		return OwnerAccessView{}, identity.ErrNotFound
	}
	return s.view(ctx, a)
}

func (s *Service) view(ctx context.Context, a identity.OwnerAccess) (OwnerAccessView, error) {
	key, err := s.store.APIKeyByID(ctx, a.KeyID)
	if err != nil {
		return OwnerAccessView{}, err
	}
	c, err := s.store.OAuthClientByID(ctx, *key.ClientID)
	if err != nil {
		return OwnerAccessView{}, err
	}
	now := s.kernel.Now()
	if a.State == identity.OwnerAccessGranted && a.Until != nil && expired(*a.Until, now) {
		a.State = identity.OwnerAccessEnded
	}
	if a.State == identity.OwnerAccessWaiting && expired(a.CreatedAt.Add(OwnerRequestLifetime), now) {
		a.State = identity.OwnerAccessRefused
	}
	if a.State == identity.OwnerAccessWaiting && (key.Revoked || expired(key.ExpiresAt, now)) {
		a.State = identity.OwnerAccessEnded
	}
	return OwnerAccessView{OwnerAccess: a, ServiceAccountID: key.UserID, Client: summary(c)}, nil
}

// WaitingForMe lists the requests waiting for the caller, a person in a
// browser session, newest first; none of a tool whose grant ended.
func (s *Service) WaitingForMe(ctx context.Context) ([]OwnerAccessView, error) {
	p, err := s.kernel.RequireSession(ctx)
	if err != nil {
		return nil, err
	}
	waiting, err := s.store.WaitingOwnerAccessOf(ctx, p.UserID, s.kernel.Now().Add(-OwnerRequestLifetime))
	if err != nil {
		return nil, err
	}
	out := make([]OwnerAccessView, 0, len(waiting))
	for _, a := range waiting {
		v, err := s.view(ctx, a)
		if err != nil {
			return nil, err
		}
		if v.State == identity.OwnerAccessWaiting {
			out = append(out, v)
		}
	}
	return out, nil
}

func ownerAccessTarget(id uuid.UUID) string { return "oauth-owner-access/" + id.String() }

func sortedChannels(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return nil
	}
	return slices.Compact(slices.SortedFunc(slices.Values(ids), uuid.UUID.Compare))
}

func joinIDs(ids []uuid.UUID) string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return strings.Join(out, ",")
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
