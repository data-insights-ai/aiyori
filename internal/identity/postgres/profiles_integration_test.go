// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"sync"
	"testing"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Profiles, renames and avatars against the real schema, as the app
// login, with their events in the outbox.
func TestProfilesAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	woken := 0
	store := postgres.NewStore(pool, postgres.WithOutbox(outbox.NewWriter(outbox.Table(pool), func() { woken++ })))
	service, err := identity.NewService(store, identitytest.NewCeremonies(), &identitytest.Authenticator{},
		settingsWith(identity.ScopeIdentityAdminRead, identity.ScopeIdentityAdminWrite),
		identity.WithAvatars(membackend.New()))
	if err != nil {
		t.Fatal(err)
	}
	pics := pictures.New(service, store)
	invite, err := invitations.New(service, store).Bootstrap(t.Context(), "ada@example.org", identity.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	ada, _ := register(t, accounts.New(service, store), invite.Link, "Ada")
	asAda := principal(t, service, ada.Token)

	_, err = people.New(service, store).UpdateProfile(asAda, people.ProfileChange{
		DisplayName: new("Ada Lovelace"), Title: new("Founder"), TimeZone: new("Europe/London"),
	})
	if err != nil {
		t.Fatal(err)
	}
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewGray(image.Rect(0, 0, 10, 20))); err != nil {
		t.Fatal(err)
	}
	withAvatar, err := pics.SetAvatar(asAda, pictures.AvatarUpload{ContentType: "image/png", Body: &img})
	if err != nil {
		t.Fatal(err)
	}
	// Setting the avatar kept the texts, and saving texts keeps the avatar.
	after, err := people.New(service, store).UpdateProfile(asAda, people.ProfileChange{Pronouns: new("she/her")})
	if err != nil {
		t.Fatal(err)
	}
	if after.DisplayName != "Ada Lovelace" || after.Title != "Founder" || after.Avatar != withAvatar.Avatar || after.TimeZone != "Europe/London" {
		t.Errorf("profile %+v", after)
	}
	entries, err := people.New(service, store).Directory(asAda)
	if err != nil || len(entries) != 1 || entries[0].Avatar != withAvatar.Avatar || entries[0].Title != "Founder" {
		t.Errorf("directory %+v, %v", entries, err)
	}
	if err := pics.RemoveAvatar(asAda); err != nil {
		t.Fatal(err)
	}
	var count int
	err = pool.Pool().QueryRow(t.Context(), "SELECT count(*) FROM outbox.outbox_entries WHERE routing_key = $1", identity.DirectoryTopic).Scan(&count)
	if err != nil {
		t.Fatal(err)
	}
	// Ada's account.created and four profile.updated.
	if count != 5 || woken != 5 {
		t.Errorf("%d events, relay woken %d times; want 5 each", count, woken)
	}
}

// Changes of different fields at once all hold, on a new profile row and
// on an existing one: each writes only its own field.
func TestConcurrentProfileChangesAllHold(t *testing.T) {
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, postgres.WithOutbox(outbox.NewWriter(outbox.Table(pool), func() {})))
	service, err := identity.NewService(store, identitytest.NewCeremonies(), &identitytest.Authenticator{},
		settingsWith(identity.ScopeIdentityAdminRead, identity.ScopeIdentityAdminWrite))
	if err != nil {
		t.Fatal(err)
	}
	invite, err := invitations.New(service, store).Bootstrap(t.Context(), "ada@example.org", identity.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	ada, _ := register(t, accounts.New(service, store), invite.Link, "Ada")
	asAda := principal(t, service, ada.Token)
	for _, round := range []string{"1", "2"} {
		changes := []people.ProfileChange{
			{Title: new("Founder " + round)}, {Pronouns: new("she/" + round)},
			{Phone: new("+43 " + round)}, {EmailVisible: new(round == "1")},
		}
		var wg sync.WaitGroup
		errs := make([]error, len(changes))
		for i, c := range changes {
			wg.Go(func() { _, errs[i] = people.New(service, store).UpdateProfile(asAda, c) })
		}
		wg.Wait()
		if err := errors.Join(errs...); err != nil {
			t.Fatal(err)
		}
		p, err := people.New(service, store).Profile(asAda, ada.User.ID)
		if err != nil || p.Title != "Founder "+round || p.Pronouns != "she/"+round || p.Phone != "+43 "+round || p.EmailVisible != (round == "1") {
			t.Errorf("round %s: %+v, %v", round, p.Profile, err)
		}
	}
}
