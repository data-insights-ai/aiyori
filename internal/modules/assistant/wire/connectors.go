// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	assistantpostgres "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// apiConnectors is the connectors module's service in the api, bound to
// the skills service: connectors are managed in the scopes skills are.
func apiConnectors(core module.Core, skillsService *skills.Service) (*connectors.Service, error) {
	service, ok := core.Needed[connectors.ModuleName].(*connectors.Service)
	if !ok || service == nil {
		return nil, errors.New("the connectors module offers no service (Module.Needs)")
	}
	service.Bind(skills.ForConnectors{Service: skillsService})
	return service, nil
}

// workConnectors are the connectors module's runtime in the work role,
// which answers runs with the side's connection, bound to a skills
// service that stores imported skills as the person who asked and tells
// their screens through the work role's outbox.
func workConnectors(core module.Core, pool *pgxbackend.Pool, events *outbox.Writer, cfg aiConfig, chats *chat.Service,
	identities module.Accounts, bills *billing.Service, audits skills.Audit,
) (*connectors.Runtime, error) {
	runtime, ok := core.Needed[connectors.ModuleName].(*connectors.Runtime)
	if !ok || runtime == nil {
		return nil, errors.New("the connectors module offers no runtime (Module.Needs)")
	}
	told := changesTold{admins: identities.Core(), outbox: []assistantpostgres.Option{assistantpostgres.WithOutbox(events)}}
	assistants := assistant.NewService(assistantpostgres.NewStore(pool), identities, cfg.provider, bills)
	scopes := skills.ForConnectors{Service: told.skills(assistantpostgres.NewSkills(pool, told.outbox...), chats, assistants, audits, core.Logger)}
	runtime.Bind(scopes, scopes)
	return runtime, nil
}

// removedConnector hears that a connector went (connectors.Removed):
// the skills it imported go with it.
func removedConnector(skillsService *skills.Service) module.Hear {
	return func(ctx context.Context, payload []byte) error {
		var e struct {
			ConnectorID uuid.UUID `json:"connectorId"`
		}
		if err := json.Unmarshal(payload, &e); err != nil || e.ConnectorID == (uuid.UUID{}) {
			return fmt.Errorf("assistant: a connector's removal: %w", errors.Join(err, errors.New("no connector")))
		}
		return skillsService.RemoveImportedBy(ctx, e.ConnectorID)
	}
}

// switchedConnectors is the connectors' runtime as runs call it while an
// admin may switch the remote connectors off, the assistants' part
// (assistant.SwitchConnectors) or the connectors module: a new run is
// then offered none and a call is refused, while a long job under way is
// still followed to its end.
type switchedConnectors struct {
	runs.ConnectorRuntime
	on func() bool
}

// errConnectorsOff is a connector's call while the connectors are switched off.
var errConnectorsOff = errors.New("the remote connectors are switched off by an admin")

func (c switchedConnectors) Tools(ctx context.Context, r connectors.Run) (connectors.Offer, error) {
	if !c.on() {
		return connectors.Offer{}, nil
	}
	return c.ConnectorRuntime.Tools(ctx, r)
}

func (c switchedConnectors) Call(ctx context.Context, r connectors.Run, t connectors.Tool, input map[string]any, tasks bool) (connectors.Result, error) {
	if !c.on() {
		return connectors.Result{}, errConnectorsOff
	}
	return c.ConnectorRuntime.Call(ctx, r, t, input, tasks)
}

// connectorsOn says whether runs may use the remote connectors now.
func connectorsOn(core module.Core) func() bool {
	return func() bool {
		return core.On(connectors.ModuleName) && core.On(module.Part(Name, assistant.SwitchConnectors))
	}
}

// runsHeld says the assistants' new runs wait (runs.Slots.HoldWhile):
// an admin switched their runs off.
func runsHeld(core module.Core) func() bool {
	return func() bool { return !core.On(module.Part(Name, assistant.SwitchRuns)) }
}

// partsOn says whether an admin left a part of the assistants' outside
// work on (assistant.Switches), for the tools a new run gets.
func partsOn(core module.Core) func(string) bool {
	return func(part string) bool { return core.On(module.Part(Name, part)) }
}
