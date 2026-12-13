// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package oauth_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/oauth"
)

// stepUp starts a second request and answers the account of the
// person's grant for the client, which the consent page preselects.
func (w world) stepUp(t *testing.T) (uuid.UUID, uuid.UUID) {
	t.Helper()
	id := w.authorize(t, "")
	c, err := w.s.Request(w.h.As(w.person.Token), id)
	if err != nil || len(c.Granted) != 1 {
		t.Fatalf("the second request: %+v %v, want the grant there is", c.Granted, err)
	}
	return id, c.Granted[0].UserID
}

func (w world) addedMails() int {
	return len(slices.DeleteFunc(w.h.Store.Notices(w.person.User.ID), func(n identity.Notice) bool {
		return n.Kind != identity.NoticeOAuthScopesAdded
	}))
}

// A consent for a grant there is only adds: the channels and end it keeps
// are refused rather than dropped, and leaving the message's yes out
// keeps it.
func TestAStepUpChangesOnlyWhatItCan(t *testing.T) {
	w := newWorld(t)
	w.connect(t, oauth.Approval{MessageIsYes: new(true)})
	id, account := w.stepUp(t)
	end := w.h.Now.Add(24 * time.Hour)
	for name, a := range map[string]oauth.Approval{
		"channels": {Channels: []uuid.UUID{uuid.NewV7()}},
		"end":      {ExpiresAt: &end},
	} {
		a.ServiceAccountID, a.Scopes = &account, []string{identity.ScopeIdentityRead}
		if _, err := w.s.Approve(w.h.As(w.person.Token), id, a); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("a step-up with its own %s: %v, want ErrInvalidInput", name, err)
		}
	}
	w.code(t, id, oauth.Approval{ServiceAccountID: &account, Scopes: []string{identity.ScopeIdentityRead}})
	grants, err := w.h.Store.GrantsOfClientByOwner(context.Background(), w.client.Client.ID, w.person.User.ID, w.h.Now)
	if err != nil || len(grants) != 1 || !grants[0].OwnerMessageYes {
		t.Errorf("after a step-up without messageIsYes: %+v %v, want the yes kept", grants, err)
	}
	if n := w.addedMails(); n != 0 {
		t.Errorf("%d mails about more access, want none: nothing was added", n)
	}
}

// Turning the message's yes on is more access, mailed like a scope.
func TestAStepUpThatLetsAMessageBeTheYesIsMailed(t *testing.T) {
	w := newWorld(t)
	w.connect(t, oauth.Approval{})
	id, account := w.stepUp(t)
	w.code(t, id, oauth.Approval{ServiceAccountID: &account, Scopes: []string{identity.ScopeIdentityRead}, MessageIsYes: new(true)})
	if n := w.addedMails(); n != 1 {
		t.Errorf("%d mails about more access, want 1", n)
	}
}

// An approval the grant's rules refuse creates no account: none counts
// against the person's limit for a consent that could never succeed.
func TestARefusedApprovalCreatesNoAccount(t *testing.T) {
	w := newWorld(t)
	id := w.authorize(t, "")
	tooLate := w.h.Now.AddDate(2, 0, 0)
	for name, a := range map[string]oauth.Approval{
		"an end two years ahead": {ExpiresAt: &tooLate},
		"a channel limit":        {Channels: []uuid.UUID{uuid.NewV7()}},
	} {
		a.NewServiceAccount, a.Scopes = "Tool", []string{identity.ScopeIdentityRead}
		if _, err := w.s.Approve(w.h.As(w.person.Token), id, a); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("a new account with %s: %v, want ErrInvalidInput", name, err)
		}
	}
	mine, err := w.h.ServiceAccounts.MyServiceAccounts(w.h.As(w.person.Token))
	if err != nil {
		t.Fatal(err)
	}
	if len(mine) != 0 {
		t.Errorf("accounts after the refused approvals %+v, want none", mine)
	}
}

// A standing delegation lends the owner's reading until the grant ends,
// up to a year, so it needs a recent sign-in like a new API key; a yes
// for one request does not.
func TestAStandingYesNeedsARecentSignIn(t *testing.T) {
	w := newWorld(t)
	p, err := w.grant(t, w.connect(t, oauth.Approval{}), "")
	if err != nil {
		t.Fatal(err)
	}
	var asked [2]uuid.UUID
	for i := range asked {
		a, err := w.s.RequestOwnerAccess(identity.WithPrincipal(context.Background(), p), oauth.OwnerAccessRequest{
			Scopes: []string{identity.ScopeIdentityRead}, Reason: "summarize what you missed",
		})
		if err != nil {
			t.Fatal(err)
		}
		asked[i] = a.ID
	}
	w.h.Advance(time.Hour)
	_, err = w.s.Decide(w.h.As(w.person.Token), asked[0], oauth.DecideStanding)
	if !errors.Is(err, identity.ErrSignInAgain) {
		t.Errorf("a standing yes from a session of an hour ago: %v, want ErrSignInAgain", err)
	}
	_, err = w.s.Decide(w.h.As(w.person.Token), asked[1], oauth.DecideRequest)
	if err != nil {
		t.Errorf("a yes for one request from a session of an hour ago: %v", err)
	}
}

// Each request that waits mails the owner, and refusing it frees a
// waiting slot: a day's budget per grant keeps a tool from mailing its
// owner on and on.
func TestAToolMailsItsOwnerOnlyAsOftenAsItsDailyBudget(t *testing.T) {
	w := newWorld(t)
	limited, err := oauth.New(w.h.Service, w.h.Store, oauth.WithOwnerRequestLimit(identitytest.NewBudget(2)))
	if err != nil {
		t.Fatal(err)
	}
	p, err := w.grant(t, w.connect(t, oauth.Approval{}), "")
	if err != nil {
		t.Fatal(err)
	}
	ask := func() error {
		a, err := limited.RequestOwnerAccess(identity.WithPrincipal(context.Background(), p), oauth.OwnerAccessRequest{
			Scopes: []string{identity.ScopeIdentityRead}, Reason: "summarize what you missed",
		})
		if err != nil {
			return err
		}
		_, err = limited.Decide(w.h.As(w.person.Token), a.ID, oauth.DecideRefused)
		return err
	}
	for range 2 {
		if err := ask(); err != nil {
			t.Fatal(err)
		}
	}
	asked := func() int {
		return len(slices.DeleteFunc(w.h.Store.Notices(w.person.User.ID), func(n identity.Notice) bool {
			return n.Kind != identity.NoticeOwnerAccessRequested
		}))
	}
	if got := asked(); got != 2 {
		t.Fatalf("%d mails of requests, want 2", got)
	}
	if err := ask(); !errors.Is(err, identity.ErrRateLimited) {
		t.Errorf("a third request in a day: %v, want ErrRateLimited", err)
	}
	if got := asked(); got != 2 {
		t.Errorf("%d mails after the request over the budget, want 2", got)
	}
}
