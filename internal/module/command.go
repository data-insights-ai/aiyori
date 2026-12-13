// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"context"
	"log/slog"
	"time"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/visitors"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Command is a role a module adds to the binary, aiyori <Name>, run
// outside the api and the work role as the login its service is given.
type Command struct {
	// Name is the role's name in the binary; the demo's is its module's.
	Name string
	// Usage is the role's line in the binary's usage, after its name.
	Usage string
	// Standalone runs the role without the core: no database and none of
	// the core's settings, its CommandCore the logger alone (the
	// assistant's proxies, which reach no database).
	Standalone bool
	// API runs the role as the api, in its container: its CommandCore
	// holds CommandAPI and no demo operations (the imports' import-archive).
	API bool
	// Quiet runs a developer's tool (writing generated files) without the
	// service's startup log, whose output a build reads; only its error
	// is printed. It implies Standalone.
	Quiet bool
	// Run runs the role with its flags; it reads its settings through env.
	Run func(ctx context.Context, env *Env, core CommandCore, args []string) error
}

// CommandCore is what the core hands a module's role: the core's own
// operations on the database the role's login reaches. The demo reset
// is the core's, as it empties every listed schema.
type CommandCore struct {
	Logger *slog.Logger
	// MCPTools are every module's MCP tools (Module.MCPTools), for a
	// role that lists them.
	MCPTools []MCPTool
	// PublicURL is the origin of the public API.
	PublicURL string
	// Demo is the installation's demo mode (DEMO_MODE); nil while off.
	Demo *identity.DemoSettings
	// ResetDemo empties a demo database, every schema of the core and the
	// listed modules, and the attachments' files, as the schema owner; it
	// refuses a workspace's database (identity.CheckDemo).
	ResetDemo func(ctx context.Context) error
	// PersonaKeys mints the demo personas' keys, valid until then; done
	// deletes them.
	PersonaKeys func(ctx context.Context, until time.Time) (creds []visitors.DemoCredential, done func(context.Context) error, err error)
	// API is what the api reaches, for a role run as the api
	// (Command.API); nil otherwise.
	API *CommandAPI
}

// CommandAPI is what a role run as the api reaches, as the api reaches
// it: its database login (the workload certificate), its outbox, whose
// commits wake the api's relay, its job inserts, its encrypted blob store,
// which only the api may open, and its audit log, where the role records
// as the operator. Identity is identity's core without its parts.
type CommandAPI struct {
	Pool     *pgxbackend.Pool
	Events   *outbox.Writer
	Insert   *river.Client[pgx.Tx]
	Blobs    storage.Storage
	Audit    *audit.Service
	Identity *identity.Service
}
