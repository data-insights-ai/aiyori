// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package rekey

import (
	"bytes"
	"crypto/rand"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/crypto/v2/envelope"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// rekey as the api's login on a migrated database: it may read every
// listed column, and re-wraps a GIF key and a shared channel's secret,
// whose column it may now update, so both open under the new key alone.
func TestRekeyReWrapsEveryColumnAsTheAPILogin(t *testing.T) {
	pool, _ := testdb.New(t)
	ctx := t.Context()
	old := kek(t, "secrets-kek-old", key(1), nil)
	gif, err := envelope.NewBox(old, "gif").Seal(ctx, []byte("giphy key"), "giphy")
	if err != nil {
		t.Fatal(err)
	}
	share, err := envelope.NewBox(old, "share").Seal(ctx, []byte("signing secret"), "share")
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Pool().Exec(ctx, `INSERT INTO gifs.settings (enabled, provider, sealed_key, updated_by, updated_at)
		VALUES (true, 'giphy', $1, $2, now())`, gif, uuid.NewV7())
	if err != nil {
		t.Fatal(err)
	}
	hash := make([]byte, 32)
	_, _ = rand.Read(hash)
	_, err = pool.Pool().Exec(ctx, `INSERT INTO shares.shares (id, channel_id, state, code_hash, expires_at, sealed_secret, created_by, created_at)
		VALUES ($1, $2, 'invited', $3, $4, $5, $6, now())`, uuid.NewV7(), uuid.NewV7(), hash, time.Now().Add(time.Hour), share, uuid.NewV7())
	if err != nil {
		t.Fatal(err)
	}
	keks := map[module.SealingKey]envelope.KEK{
		module.SecretsKey: kek(t, "secrets-kek-new", key(2), map[string][]byte{"secrets-kek-old": key(1)}),
		module.AIKeysKey:  kek(t, "ai-keys-kek-new", key(3), nil),
	}
	for run := range 2 {
		var out strings.Builder
		err := All(ctx, Columns(), On(pool.Pool()), keks, &out)
		want := "gifs.settings.sealed_key: 1 re-wrapped, 0"
		if run == 1 {
			want = "gifs.settings.sealed_key: 0 re-wrapped, 1"
		}
		if err != nil || !strings.Contains(out.String(), want) {
			t.Fatalf("run %d: %v\n%s", run, err, out.String())
		}
	}
	alone := kek(t, "secrets-kek-new", key(2), nil)
	var got []byte
	if err := pool.Pool().QueryRow(ctx, `SELECT sealed_key FROM gifs.settings`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if plain, err := envelope.NewBox(alone, "gif").Open(ctx, got, "giphy"); err != nil || !bytes.Equal(plain, []byte("giphy key")) {
		t.Errorf("GIF key: %q, %v", plain, err)
	}
	if err := pool.Pool().QueryRow(ctx, `SELECT sealed_secret FROM shares.shares`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if plain, err := envelope.NewBox(alone, "share").Open(ctx, got, "share"); err != nil || !bytes.Equal(plain, []byte("signing secret")) {
		t.Errorf("share secret: %q, %v", plain, err)
	}
}
