// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package rekey re-wraps every value the database keeps sealed with a
// key-encryption key under that key's current version, after a rotation
// moved the old one to the older keys (`aiyori rekey`,
// deploy/OPERATIONS.md), with rho-kit's envelope.RewrapColumn on its
// PostgreSQL adapter (crypto/envelope/pgcolumn). Only the data key's
// wrapping changes, so rekey needs neither a value's purpose nor what it
// is bound to.
//
// Each value is replaced on its own, in its row (module.Sealed.RowKey),
// only if it is still the value read, and a value already under the
// current key is left alone: a run is idempotent, a run that stopped
// half-way is finished by running it again, and a value the api writes
// meanwhile is kept.
package rekey

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/bds421/rho-kit/crypto/envelope/pgcolumn/v2"
	"github.com/bds421/rho-kit/crypto/v2/envelope"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/app/settings"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// identity is what the core seals under SECRETS_KEK: sign-on's client
// secrets and SAML service provider keys (internal/identity/signon), and
// of an open anonymous poll the secret chat derives its voters' keys from
// or, in an encrypted channel, the key it signs ballot tokens with
// (docs/explanation/documents-and-polls.md).
var identity = []module.Sealed{
	{Table: "identity.sign_on_providers", Column: "client_secret", RowKey: "id", Key: module.SecretsKey},
	{Table: "identity.sign_on_providers", Column: "sp_key", RowKey: "id", Key: module.SecretsKey},
	{Table: "chat.anonymous_polls", Column: "secret", RowKey: "message_id", Key: module.SecretsKey},
	{Table: "chat.ballot_keys", Column: "private_key", RowKey: "user_id", Key: module.SecretsKey},
	{Table: "chat.sealed_anonymous_polls", Column: "private_key", RowKey: "message_id", Key: module.SecretsKey},
}

// Columns are every sealed column: the core's and each listed module's
// (module.Schema.Sealed).
func Columns() []module.Sealed {
	columns := append([]module.Sealed(nil), identity...)
	for _, m := range features.List() {
		if m.Schema != nil {
			columns = append(columns, m.Schema.Sealed...)
		}
	}
	return columns
}

// Database runs fn on the api's database as the api's login, which reads
// and updates every sealed column; app's one-shot roles connect it.
type Database func(fn func(*pgxbackend.Pool) error) error

// Run is `aiyori rekey`: it re-wraps every sealed column with the api's
// keys (SECRETS_KEK, the AI keys' private key and their older keys, and
// the former AI_KEYS_KEK, which only opens) and prints what it
// did per column. Every deploy runs it after the migrations and before the
// api and the work role, which start only once it succeeded.
func Run(withDatabase Database, stdout io.Writer) error {
	if err := run(withDatabase, stdout); err != nil {
		return fmt.Errorf("rekey: %w; the api and the work role start once every sealed value is under the current key "+
			"(deploy/OPERATIONS.md, Key-encryption keys)", err)
	}
	return nil
}

func run(withDatabase Database, stdout io.Writer) error {
	var errs []error
	secrets, former := settings.LoadKEK(settings.SecretsKEK, &errs), settings.FormerAIKeysKEK(&errs)
	// The tokens the api opens itself moved from the former AI_KEYS_KEK
	// under SECRETS_KEK; their columns open with both until moved.
	if secrets != nil && former != nil {
		secrets = envelope.WithOlder(secrets, former)
	}
	ai := settings.LoadAIKeysOpener(&errs)
	settings.CheckAIKeysPair(ai, &errs)
	keks := map[module.SealingKey]envelope.KEK{module.SecretsKey: secrets, module.AIKeysKey: ai}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	return withDatabase(func(db *pgxbackend.Pool) error {
		return All(context.Background(), Columns(), On(db.Pool()), keks, stdout)
	})
}

// On opens each sealed column in db, the api's database.
func On(db pgxbackend.Querier) func(module.Sealed) (envelope.Column, error) {
	return func(s module.Sealed) (envelope.Column, error) {
		schema, table, _ := strings.Cut(s.Table, ".")
		return pgcolumn.New(db, pgcolumn.Spec{Schema: schema, Table: table, Key: s.RowKey, Value: s.Column, Where: s.Where})
	}
}

// All re-wraps every column, each under the KEK of its key, and prints
// one line per column. A value it cannot re-wrap does not stop the others;
// the error names every column that kept one.
func All(ctx context.Context, columns []module.Sealed, open func(module.Sealed) (envelope.Column, error),
	keks map[module.SealingKey]envelope.KEK, out io.Writer,
) error {
	var errs []error
	for _, s := range columns {
		kek := keks[s.Key]
		if kek == nil {
			return fmt.Errorf("%s.%s: no key %s", s.Table, s.Column, s.Key)
		}
		column, err := open(s)
		if err != nil {
			return fmt.Errorf("%s.%s: %w", s.Table, s.Column, err)
		}
		n, err := envelope.RewrapColumn(ctx, column, kek)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s.%s: %w", s.Table, s.Column, err))
		}
		_, _ = fmt.Fprintf(out, "%s.%s: %d re-wrapped, %d already under %s, %d changed meanwhile, %d failed\n",
			s.Table, s.Column, n.Rewrapped, n.Current, kek.KeyID(), n.Changed, n.Failed)
	}
	return errors.Join(errs...)
}
