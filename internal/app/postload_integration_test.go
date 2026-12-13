// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"context"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Posting holds one connection of the pool for its transaction and must
// not wait for a second one inside it: on a pool of one connection, more
// posts than connections all finish (an admin is there, so each post's
// statistics hint has someone to go to).
func TestConcurrentPostsFinishOnAPoolOfOne(t *testing.T) {
	_, name := testdb.New(t)
	pool := testdb.Connect(t, testdb.Server()+" dbname="+name+" user=aiyori_app pool_max_conns=1")
	w := chatWorldOn(t, pool)
	w.account("Admin", identity.RoleAdmin)
	general := w.channel(chat.KindPublic, "general")

	// A wedged pool waits for ever; the deadline turns it into a failure.
	ctx, cancel := context.WithTimeout(w.ada, 30*time.Second)
	defer cancel()
	errs := make(chan error, 8)
	var wg sync.WaitGroup
	for range cap(errs) {
		wg.Go(func() {
			_, err := w.posts.Post(ctx, general, chat.NewMessage{Markdown: "at once"})
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// An encrypted channel's post runs chat's transaction inside the
// encryption group's (the share lock that orders it before a commit), a
// delete asks the holds module inside chat's, and a poster list asks
// identity inside it: on a pool of one connection, each joins the
// transaction it runs in and finishes.
func TestAnEncryptedPostADeleteAndPostersFinishOnAPoolOfOne(t *testing.T) {
	_, name := testdb.New(t)
	pool := testdb.Connect(t, testdb.Server()+" dbname="+name+" user=aiyori_app pool_max_conns=1")
	// Turned on before the world caches the workspace's rules.
	if _, err := pool.Pool().Exec(t.Context(), "UPDATE identity.workspace SET encrypted_channels = true"); err != nil {
		t.Fatal(err)
	}
	w := complianceOn(t, pool, time.Now)
	ada := as(person(t, pool, identity.RoleMember), identity.RoleMember)
	vault := must(w.parts.Channels.CreateChannel(ada, channels.NewChannel{Name: "vault", Kind: chat.KindPrivate, Encrypted: true}))(t)
	const started = `INSERT INTO encryption.groups
		(channel_id, generation, epoch, group_info, initial_group_info, started_at, updated_at)
		VALUES ($1, 0, 0, '\x01', '\x01', now(), now())`
	if _, err := pool.Pool().Exec(t.Context(), started, vault.ID); err != nil {
		t.Fatal(err)
	}
	general := must(w.parts.Channels.CreateChannel(ada, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)

	// A wedged pool waits for ever; the deadline turns it into a failure.
	ctx, cancel := context.WithTimeout(ada, 30*time.Second)
	defer cancel()
	sealed := must(w.parts.Messages.Post(ctx, vault.ID, chat.NewMessage{Sealed: &chat.Sealed{Ciphertext: "AAEC", Epoch: 0}}))(t)
	plain := must(w.parts.Messages.Post(ctx, general.ID, chat.NewMessage{Markdown: "soon gone"}))(t)
	for _, id := range []uuid.UUID{plain.ID, sealed.ID} {
		if err := w.parts.Messages.Delete(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	bob := person(t, pool, identity.RoleMember)
	if _, err := w.parts.Channels.SetPosters(ctx, general.ID, []chat.Poster{{Kind: chat.PosterAccount, ID: bob}}); err != nil {
		t.Fatal(err)
	}
}
