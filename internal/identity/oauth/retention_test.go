// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package oauth_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/oauth"
)

// A grant keeps one refresh family however often it refreshes, and a
// copy of any of its refresh tokens ends the grant at any age (RFC 9700
// section 4.14.2); the sweep drops only the previous token and its
// sealed answer once the retry minute passed.
func TestACopyLongAfterTheRotationStillEndsTheGrant(t *testing.T) {
	w := newWorld(t)
	first := w.connect(t, oauth.Approval{})
	latest := first
	for range 5 {
		next, err := w.refresh(latest.RefreshToken)
		if err != nil {
			t.Fatal(err)
		}
		latest = next
		w.h.Advance(time.Hour)
	}
	w.h.Advance(30 * 24 * time.Hour)
	if _, err := w.s.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	family, _, _ := strings.Cut(strings.TrimPrefix(latest.RefreshToken, identity.RefreshTokenPrefix), ".")
	kept, err := w.h.Store.OAuthRefreshFamilyByHash(context.Background(), identity.TokenHash(family))
	if err != nil || kept.Successor != nil || kept.PreviousHash != nil || !bytes.Equal(kept.CurrentHash, identity.TokenHash(latest.RefreshToken)) {
		t.Fatalf("the family after the sweep: %+v %v, want only its current token", kept, err)
	}
	if _, err := w.refresh(first.RefreshToken); !invalidGrant(err) {
		t.Errorf("the first refresh token a month later: %v, want invalid_grant", err)
	}
	if _, err := w.refresh(latest.RefreshToken); !invalidGrant(err) {
		t.Errorf("the grant's refresh token after the copy: %v, want the grant ended", err)
	}
	if _, err := w.h.Store.OAuthRefreshFamilyByHash(context.Background(), identity.TokenHash(family)); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("the family of the ended grant: %v, want it deleted", err)
	}
}

// A tool's request, with its reason, goes a day after it no longer lets
// the tool read.
func TestTheSweepDeletesARefusedRequestAfterADay(t *testing.T) {
	w := newWorld(t)
	p, err := w.grant(t, w.connect(t, oauth.Approval{}), "")
	if err != nil {
		t.Fatal(err)
	}
	asked, err := w.s.RequestOwnerAccess(identity.WithPrincipal(context.Background(), p), oauth.OwnerAccessRequest{
		Scopes: []string{identity.ScopeIdentityRead}, Reason: "summarize what you missed",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Decide(w.h.As(w.person.Token), asked.ID, oauth.DecideRefused); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := w.h.Store.OwnerAccessByID(context.Background(), asked.ID); err != nil {
		t.Fatalf("a request refused just now: %v, want it kept", err)
	}
	w.h.Advance(oauth.OwnerAccessKept)
	if _, err := w.s.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := w.h.Store.OwnerAccessByID(context.Background(), asked.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("a request refused a day ago: %v, want ErrNotFound", err)
	}
}

// A grant revoked where keys are revoked, one or all of its account's,
// loses its tokens and refresh family at once, not at its original end.
func TestARevokedGrantKeepsNoTokensOrFamily(t *testing.T) {
	for name, revoke := range map[string]func(w world, account, key uuid.UUID) error{
		"its key": func(w world, account, key uuid.UUID) error {
			return w.h.ServiceAccounts.RevokeServiceAccountKey(w.h.As(w.person.Token), account, key)
		},
		"every key of its account": func(w world, account, _ uuid.UUID) error {
			_, err := w.h.ServiceAccounts.DisableMyServiceAccount(w.h.As(w.person.Token), account)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			tokens := w.connect(t, oauth.Approval{})
			access, err := w.s.Server().AccessToken(context.Background(), tokens.AccessToken)
			if err != nil {
				t.Fatal(err)
			}
			keyID := uuid.MustParse(access.GrantID)
			key, err := w.h.Store.APIKeyByID(context.Background(), keyID)
			if err != nil {
				t.Fatal(err)
			}
			if err := revoke(w, key.UserID, keyID); err != nil {
				t.Fatal(err)
			}
			family, _, _ := strings.Cut(strings.TrimPrefix(tokens.RefreshToken, identity.RefreshTokenPrefix), ".")
			_, err = w.h.Store.OAuthRefreshFamilyByHash(context.Background(), identity.TokenHash(family))
			if !errors.Is(err, identity.ErrNotFound) {
				t.Errorf("the family of the revoked grant: %v, want it deleted", err)
			}
			_, err = w.h.Store.OAuthTokenByHash(context.Background(), identity.TokenHash(tokens.AccessToken))
			if !errors.Is(err, identity.ErrNotFound) {
				t.Errorf("the access token of the revoked grant: %v, want it deleted", err)
			}
		})
	}
}

// waitingFor is a tool whose grant ends at ends and its request that waits
// for the owner.
func (w world) waitingFor(t *testing.T, ends time.Time) (identity.Principal, oauth.OwnerAccessView) {
	t.Helper()
	tool, err := w.grant(t, w.connect(t, oauth.Approval{ExpiresAt: &ends}), "")
	if err != nil {
		t.Fatal(err)
	}
	asked, err := w.s.RequestOwnerAccess(identity.WithPrincipal(context.Background(), tool), oauth.OwnerAccessRequest{
		Scopes: []string{identity.ScopeIdentityRead}, Reason: "summarize",
	})
	if err != nil {
		t.Fatal(err)
	}
	return tool, asked
}

// A tool disconnected while its request waits asks nobody any more: the
// request leaves the owner's list, whose pages hear of it, and takes no
// answer.
func TestADisconnectedToolsRequestWaitsNoMore(t *testing.T) {
	for name, end := range map[string]func(w world, account, key uuid.UUID) error{
		"its key revoked": func(w world, account, key uuid.UUID) error {
			return w.h.ServiceAccounts.RevokeServiceAccountKey(w.h.As(w.person.Token), account, key)
		},
		"its account disabled": func(w world, account, _ uuid.UUID) error {
			_, err := w.h.ServiceAccounts.DisableMyServiceAccount(w.h.As(w.person.Token), account)
			return err
		},
		"its grant over": func(w world, _, _ uuid.UUID) error {
			w.h.Advance(2 * time.Hour)
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			tool, asked := w.waitingFor(t, w.h.Now.Add(time.Hour))
			told := len(w.h.Store.Events())
			if err := end(w, tool.UserID, tool.KeyID); err != nil {
				t.Fatal(err)
			}
			owner := w.h.As(w.person.Token)
			waiting, err := w.s.WaitingForMe(owner)
			if err != nil || len(waiting) != 0 {
				t.Errorf("waiting %+v (%v), want none", waiting, err)
			}
			if _, err := w.s.Decide(owner, asked.ID, oauth.DecideRequest); err == nil {
				t.Error("the request of a disconnected tool took a yes")
			}
			if name != "its grant over" && !slices.Contains(w.h.Store.Events()[told:], identity.OwnerAccessEvent(w.person.User.ID)) {
				t.Error("the owner's pages were not told")
			}
		})
	}
}

// A grant that refreshed several times ends by expiry with its one refresh
// family: the sweep records that once, and a later sweep not again.
func TestAGrantEndingByExpiryIsAuditedOnce(t *testing.T) {
	log := &audittest.Recorder{}
	w := newWorld(t, identity.WithAudit(log))
	end := w.h.Now.Add(3 * time.Hour)
	tokens := w.connect(t, oauth.Approval{ExpiresAt: &end})
	for range 2 {
		w.h.Advance(time.Hour)
		next, err := w.refresh(tokens.RefreshToken)
		if err != nil {
			t.Fatal(err)
		}
		tokens = next
	}
	w.h.Advance(2 * time.Hour)
	for range 2 {
		if _, err := w.s.Sweep(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	ended := 0
	for _, e := range log.Entries() {
		if e.Action == audit.OAuthGrantEnded && e.Details["by"] == "expiry" {
			ended++
		}
	}
	if ended != 1 {
		t.Errorf("%d grants ended by expiry in %v, want 1", ended, log.Actions())
	}
}
