// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package rekey

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/crypto/v2/envelope/kekstatic"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/app/keyring/keyringtest"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// memory is a sealed column in memory, its row keys the values' indexes.
type memory struct{ values [][]byte }

func (m *memory) Read(_ context.Context, after any, limit int) ([]envelope.ColumnValue, error) {
	from := 0
	if after != nil {
		from = after.(int) + 1
	}
	var out []envelope.ColumnValue
	for i := from; i < len(m.values) && len(out) < limit; i++ {
		out = append(out, envelope.ColumnValue{Key: i, Value: m.values[i]})
	}
	return out, nil
}

func (m *memory) Replace(_ context.Context, key any, old, next []byte) (bool, error) {
	if !bytes.Equal(m.values[key.(int)], old) {
		return false, nil
	}
	m.values[key.(int)] = next
	return true, nil
}

func key(b byte) []byte { return bytes.Repeat([]byte{b}, 32) }

func kek(t *testing.T, id string, k []byte, older map[string][]byte) *kekstatic.KEK {
	t.Helper()
	kek, err := kekstatic.NewKEK(id, k)
	if err != nil {
		t.Fatal(err)
	}
	for id, k := range older {
		if err := kek.AddKey(id, k); err != nil {
			t.Fatal(err)
		}
	}
	return kek
}

// sealed seals n values under kek, each bound to its own row.
func sealed(t *testing.T, kek envelope.KEK, n int) *memory {
	t.Helper()
	m := &memory{}
	for i := range n {
		v, err := envelope.NewBox(kek, "p").Seal(context.Background(), []byte{byte(i)}, string(rune('a'+i)))
		if err != nil {
			t.Fatal(err)
		}
		m.values = append(m.values, v)
	}
	return m
}

// A value under a key no longer configured does not stop the others or
// the other columns; the run names it.
func TestRekeyGoesOnPastAValueUnderAnUnknownKey(t *testing.T) {
	ctx := context.Background()
	secrets := sealed(t, kek(t, "k-lost", key(9), nil), 1)
	secrets.values = append(secrets.values, sealed(t, kek(t, "k-old", key(1), nil), 1).values...)
	tokens := sealed(t, kek(t, "a-old", key(3), nil), 2)
	columns := map[string]*memory{"s.secrets": secrets, "s.tokens": tokens}
	keks := map[module.SealingKey]envelope.KEK{
		module.SecretsKey: kek(t, "k-new", key(2), map[string][]byte{"k-old": key(1)}),
		module.AIKeysKey:  kek(t, "a-new", key(4), map[string][]byte{"a-old": key(3)}),
	}
	var out strings.Builder
	err := All(ctx, []module.Sealed{
		{Table: "s.secrets", Column: "c", Key: module.SecretsKey},
		{Table: "s.tokens", Column: "c", Key: module.AIKeysKey},
	}, func(s module.Sealed) (envelope.Column, error) { return columns[s.Table], nil }, keks, &out)
	if err == nil || !strings.Contains(err.Error(), "s.secrets.c") || strings.Contains(err.Error(), "s.tokens") {
		t.Errorf("error %v", err)
	}
	want := "s.secrets.c: 1 re-wrapped, 0 already under k-new, 0 changed meanwhile, 1 failed\n" +
		"s.tokens.c: 2 re-wrapped, 0 already under a-new, 0 changed meanwhile, 0 failed\n"
	if out.String() != want {
		t.Errorf("printed %q", out.String())
	}
}

// Every listed column, or part of one (Where), is distinct and names a schema-qualified table, the
// key column of its rows and one of the core's keys.
func TestEverySealedColumnIsListedOnce(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range Columns() {
		name := s.Table + "." + s.Column + " " + s.Where
		listed := strings.Count(s.Table, ".") == 1 && s.Column != "" && s.RowKey != ""
		if seen[name] || !listed || (s.Key != module.SecretsKey && s.Key != module.AIKeysKey) {
			t.Errorf("column %+v", s)
		}
		seen[name] = true
	}
	if len(seen) < len(identity)+1 {
		t.Errorf("only %d columns", len(seen))
	}
}

// notSealed are the binary columns no core key seals: hashes, salts,
// public keys and certificates, pictures, and what browsers encrypt
// themselves (ADR 0006). Every other binary column is sealed.
var notSealed = map[string]bool{
	"assistant.skill_files.content": true, "assistant.skill_proposal_files.content": true,
	// A voter's key on an open anonymous poll: an HMAC under the poll's
	// sealed secret (docs/explanation/documents-and-polls.md).
	"chat.poll_choices.voter_key": true,
	// Anonymous sealed polls: public keys, what devices signed or sealed and
	// tokens anyone may verify (docs/reference/anonymous-ballots.md).
	"chat.ballot_keys.public_key": true, "chat.sealed_anonymous_polls.public_key": true,
	"chat.ballot_tokens.blinded": true, "chat.ballot_tokens.signature": true,
	"chat.anonymous_ballots.key": true, "chat.anonymous_ballots.randomizer": true, "chat.anonymous_ballots.token": true,
	"chat.anonymous_ballots.nonce": true, "chat.anonymous_ballots.ciphertext": true, "chat.anonymous_ballots.signature": true,
	"delivery.choices.digest_address_hash": true, "delivery.choices.digest_token_address": true,
	"delivery.choices.digest_token_hash": true, "delivery.choices.mail_refused_address": true,
	"delivery.push_subscriptions.auth": true, "delivery.push_subscriptions.p256dh": true,
	// The hash of a request's body.
	"idempotency.kept_messages.posted_body": true,
	"identity.api_keys.secret_hash":         true, "identity.invites.token_hash": true,
	"identity.oauth_clients.secret_hash": true, "identity.oauth_requests.code_hash": true, "identity.oauth_tokens.hash": true,
	"identity.oauth_refresh_families.hash": true, "identity.oauth_refresh_families.current_hash": true,
	"identity.oauth_refresh_families.previous_hash": true,
	// Sealed with a key only its refresh token gives, for a minute.
	"identity.oauth_refresh_families.successor": true, "identity.passkeys.credential_id": true,
	"identity.profiles.avatar_picture": true, "identity.sessions.token_hash": true,
	"identity.sign_on_providers.saml_certificates": true,
	"identity.sign_on_providers.sp_certificate":    true, "identity.users.webauthn_handle": true,
	"identity.workspace.logo":               true,
	"integrations.integrations.secret_salt": true, "integrations.integrations.token_hash": true,
	"invocations.handles.token_hash": true,
	"shares.shares.code_hash":        true, "shares.shares.secret_salt": true,
}

// Every binary column a migration creates, which no later migration drops
// with its table or by itself, is re-wrapped or named in notSealed: a
// sealed column left out would keep its old key and stop opening once
// that key is retired.
func TestEveryBinaryColumnOfTheMigrationsIsReWrappedOrNamed(t *testing.T) {
	created, gone, err := migrationsBinary("../..")
	if err != nil || len(created) == 0 {
		t.Fatalf("read migrations: %v, %d binary columns", err, len(created))
	}
	listed := map[string]bool{}
	for _, s := range Columns() {
		listed[s.Table+"."+s.Column] = true
	}
	for name := range created {
		if !listed[name] && !notSealed[name] && !hasPrefix(name, gone) && !strings.HasPrefix(name, "encryption.") {
			t.Errorf("%s is neither re-wrapped nor in notSealed", name)
		}
	}
}

var (
	createdTable  = regexp.MustCompile(`(?is)CREATE TABLE (?:IF NOT EXISTS )?([a-z0-9_]+\.[a-z0-9_]+) \((.*?)\n\);`)
	binaryColumn  = regexp.MustCompile(`(?im)^\s+([a-z0-9_]+)\s+bytea`)
	alteredTable  = regexp.MustCompile(`(?is)ALTER TABLE (?:IF EXISTS )?([a-z0-9_]+\.[a-z0-9_]+)(.*?);`)
	addedColumn   = regexp.MustCompile(`(?i)ADD COLUMN (?:IF NOT EXISTS )?([a-z0-9_]+) bytea`)
	droppedColumn = regexp.MustCompile(`(?i)DROP COLUMN (?:IF EXISTS )?([a-z0-9_]+)`)
	droppedTable  = regexp.MustCompile(`(?is)DROP TABLE (?:IF EXISTS )?([a-z0-9_.,\s]+?);`)
)

// migrationsBinary reads the Up sections of the migrations under root, in
// the order they run within a set: the binary columns they create and do
// not drop again (table.column) and the tables they drop
// ("table.", a prefix of their columns).
func migrationsBinary(root string) (map[string]bool, []string, error) {
	created := map[string]bool{}
	var gone []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.Contains(path, "migrations") || filepath.Ext(path) != ".sql" {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		up, _, _ := strings.Cut(string(raw), "-- +goose Down")
		gone = append(gone, binaryColumnsOf(up, created)...)
		return nil
	})
	return created, gone, err
}

// binaryColumnsOf adds the binary columns one Up section creates, removes
// those it drops, and returns the tables it drops.
func binaryColumnsOf(up string, created map[string]bool) []string {
	for _, m := range createdTable.FindAllStringSubmatch(up, -1) {
		for _, c := range binaryColumn.FindAllStringSubmatch(m[2], -1) {
			created[m[1]+"."+c[1]] = true
		}
	}
	for _, m := range alteredTable.FindAllStringSubmatch(up, -1) {
		for _, c := range addedColumn.FindAllStringSubmatch(m[2], -1) {
			created[m[1]+"."+c[1]] = true
		}
		for _, c := range droppedColumn.FindAllStringSubmatch(m[2], -1) {
			delete(created, m[1]+"."+c[1])
		}
	}
	var gone []string
	for _, m := range droppedTable.FindAllStringSubmatch(up, -1) {
		for table := range strings.SplitSeq(m[1], ",") {
			gone = append(gone, strings.TrimSpace(table)+".")
		}
	}
	return gone
}

func hasPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// A failed rekey says that the api and the work role wait for it, which
// is what an operator reads in the log of the stopped start.
func TestAFailedRekeySaysTheRolesWait(t *testing.T) {
	t.Setenv("SECRETS_KEK", strings.Repeat("3c", 32))
	private, public := keyringtest.X25519PEM(t)
	t.Setenv("AI_KEYS_PRIVATE_KEY", private)
	t.Setenv("AI_KEYS_PUBLIC_KEY", public)
	down := func(func(*pgxbackend.Pool) error) error { return errors.New("database unreachable") }
	err := Run(down, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "database unreachable") || !strings.Contains(err.Error(), "the api and the work role start once") {
		t.Errorf("error %v", err)
	}
}
