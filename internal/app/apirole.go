// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"

	"github.com/bds421/rho-kit/core/v2/config"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage"

	"github.com/data-insights-ai/aiyori/internal/app/auditing"
	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/app/rekey"
	"github.com/data-insights-ai/aiyori/internal/app/settings"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	chatpostgres "github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identitypostgres "github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// operator is what the operator's roles in the api's container reach:
// the api's database login, its audit log, which records them as the
// operator's, and identity's core on its store. Whoever can run a role
// there is an operator (deploy/OPERATIONS.md).
type operator struct {
	public   *url.URL
	pool     *pgxbackend.Pool
	audits   *audit.Service
	store    *identitypostgres.Store
	identity *identity.Service
}

// withOperator runs fn as the operator (invite, apiRole).
func withOperator(logger *slog.Logger, fn func(operator) error) error {
	return operatorOn(withDatabase, logger, fn)
}

// operatorOn is withOperator on the database database opens.
func operatorOn(database rekey.Database, logger *slog.Logger, fn func(operator) error) error {
	public, err := parsePublicURL(config.Get("PUBLIC_URL", ""))
	if err != nil {
		return err
	}
	trail, err := auditing.LoadConfig()
	if err != nil {
		return err
	}
	return database(func(db *pgxbackend.Pool) error {
		op := operator{public: public, pool: db}
		if op.audits, err = trail.Service(trail.Log(op.pool, logger, nil), logger); err != nil {
			return err
		}
		// An invitation tells the admins' open lists through the outbox.
		op.store = notifyingIdentities(op.pool)
		if op.identity, err = cores.OperatorIdentity(op.store, public, identity.WithAudit(op.audits)); err != nil {
			return err
		}
		return fn(op)
	})
}

// apiRole runs a module's role as the api (module.Command.API): the
// operator's core with the api's keyed blob store and job inserts. Its
// outbox notifies the api's relay as the work role's does, and its jobs
// wait for the api's and the work role's workers.
func apiRole(ctx context.Context, logger *slog.Logger, run func(module.CommandCore) error) (err error) {
	stored, err := settings.LoadStorage(settings.StorageKeyed)
	if err != nil {
		return err
	}
	blobs, err := stored.BlobStore(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, storage.Close(blobs)) }()
	return withOperator(logger, func(op operator) error {
		insert, err := jobRegistry().InsertOnly(op.pool.Pool(), logger)
		if err != nil {
			return err
		}
		return run(module.CommandCore{Logger: logger, PublicURL: origin(op.public), API: &module.CommandAPI{
			Pool: op.pool, Events: notifyingOutbox(op.pool).modules, Insert: insert, Blobs: blobs, Audit: op.audits, Identity: op.identity,
		}})
	})
}

// closeAnonymousPolls is `aiyori close-anonymous-polls`: it closes every
// open anonymous poll as the api's poll round would at its time, sealed
// and its voters audited (polls.Service.CloseAnonymous), and prints how
// many. A rollback runs it with this release's image before the release
// before starts, which knows no anonymous poll and would store a vote on
// one with its voter (deploy/OPERATIONS.md, Roll back). Closing derives
// the voters from the keys of their votes, so it reads SECRETS_KEK as the
// api does.
func closeAnonymousPolls(database rekey.Database, logger *slog.Logger, stdout io.Writer) error {
	var errs []error
	kek := settings.LoadKEK(settings.SecretsKEK, &errs)
	if err := errors.Join(errs...); err != nil {
		return err
	}
	return operatorOn(database, logger, func(op operator) error {
		store := chatpostgres.NewStore(op.pool, notifyingOutbox(op.pool).cores, chatpostgres.WithSecrets(kek))
		core := chat.NewService(store, op.identity, nil, chat.WithAudit(op.audits), chat.WithLogger(logger))
		n, err := polls.New(core, store).CloseAnonymous(context.Background())
		_, _ = fmt.Fprintf(stdout, "closed %d anonymous polls\n", n)
		return err
	})
}
