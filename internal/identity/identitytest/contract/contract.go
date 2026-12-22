// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package contract is what every store of identity's ports holds:
// identitytest's fake in its unit test and the postgres store in its
// integration test, so the fake cannot drift from the real store. A
// sub-package, as its files would take identitytest past its size limit.
package contract

import (
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/emergency"
	"github.com/data-insights-ai/aiyori/internal/identity/externalagents"
	"github.com/data-insights-ai/aiyori/internal/identity/guests"
	"github.com/data-insights-ai/aiyori/internal/identity/hosts"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/notices"
	"github.com/data-insights-ai/aiyori/internal/identity/oauth"
	"github.com/data-insights-ai/aiyori/internal/identity/passkeys"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
	"github.com/data-insights-ai/aiyori/internal/identity/provisioning"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
	"github.com/data-insights-ai/aiyori/internal/identity/settings"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/visitors"
)

// Store is every port of identity one store implements, as the fake and
// the postgres store both do.
type Store interface {
	identity.Store
	people.Store
	passkeys.Store
	externalagents.Store
	invitations.Store
	guests.Store
	hosts.Store
	settings.Store
	pictures.Store
	records.Store
	signon.Store
	provisioning.Store
	emergency.Store
	visitors.Store
	notices.Store
	oauth.Store
}

// cases are a part's contract: each case runs on an empty store.
type cases []struct {
	name string
	run  func(t *testing.T, s Store)
}

// Run runs every part's contract but that of OAuth (oauthgrants); open
// returns an empty store.
func Run(t *testing.T, open func(t *testing.T) Store) {
	for _, part := range []struct {
		name  string
		cases cases
	}{
		{"accounts", accountsCases},
		{"people", peopleCases},
		{"passkeys", passkeysCases},
		{"sessions", sessionsCases},
		{"service accounts", serviceAccountsCases},
		{"invitations", invitationsCases},
		{"guests", guestsCases},
		{"internal hosts", hostsCases},
		{"settings", settingsCases},
		{"pictures", picturesCases},
		{"records", recordsCases},
		{"ended access", endedCases},
		{"sign-on", signOnCases},
		{"provisioning", provisioningCases},
		{"emergency", emergencyCases},
		{"visitors", visitorsCases},
		{"notices", noticesCases},
	} {
		t.Run(part.name, func(t *testing.T) {
			for _, c := range part.cases {
				t.Run(c.name, func(t *testing.T) { c.run(t, open(t)) })
			}
		})
	}
}

// At is minute of the contract's day, as PostgreSQL keeps times.
func At(minute int) time.Time {
	return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC).Add(time.Duration(minute) * time.Minute)
}

// Handle is a new WebAuthn user handle.
func Handle() []byte { return []byte(rand.Text() + rand.Text())[:32] }

// newPerson is a member named name, created at minute.
func newPerson(name string, minute int) identity.User {
	return identity.User{
		ID: uuid.NewV7(), Kind: identity.KindPerson, Email: strings.ToLower(name) + "@example.org", DisplayName: name,
		Role: identity.RoleMember, Handle: Handle(), CreatedAt: At(minute),
	}
}

// Person stores a member named name, created at minute.
func Person(t *testing.T, s Store, name string, minute int) identity.User {
	t.Helper()
	return Insert(t, s, newPerson(name, minute))
}

// assistant stores an assistant named name that creator made, of owner
// (nil: the organization's).
func assistant(t *testing.T, s Store, name string, creator uuid.UUID, owner *uuid.UUID, minute int) identity.User {
	t.Helper()
	return Insert(t, s, identity.User{
		ID: uuid.NewV7(), Kind: identity.KindAssistant, DisplayName: name, Initials: name[:1], Role: identity.RoleMember,
		Handle: Handle(), CreatedAt: At(minute), CreatedBy: &creator, OwnerID: owner,
	})
}

// Insert stores u and returns it.
func Insert(t *testing.T, s Store, u identity.User) identity.User {
	t.Helper()
	if err := s.InsertUser(t.Context(), u); err != nil {
		t.Fatal(err)
	}
	return u
}

// Must fails the test on err and returns v.
func Must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// NotFound fails the test unless err is identity.ErrNotFound.
func NotFound(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("%s: %v, want ErrNotFound", what, err)
	}
}

// ids are the users' ids.
func ids(users []identity.User) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(users))
	for _, u := range users {
		out = append(out, u.ID)
	}
	return out
}

// must2 fails the test on err and returns a and b.
func must2[A, B any](a A, b B, err error) func(*testing.T) (A, B) {
	return func(t *testing.T) (A, B) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return a, b
	}
}
