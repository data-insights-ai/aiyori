// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the dictation module's composition root
// (docs/adr/0018-feature-modules.md): it builds the dictation on its
// store, the speech-to-text client through the egress client, the key's
// sealer over SECRETS_KEK and the api's limiter of recordings, and returns
// its operations. Only the module list in internal/app imports it.
package wire

import (
	"time"

	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/crypto/v2/envelope"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation/internal/openai"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation/internal/postgres"
)

// Name is the module's name: its schema and fragment.
const Name = dictation.ModuleName

// sealPurpose binds the service's key to its use under SECRETS_KEK.
const sealPurpose = "aiyori/dictation-service-key"

// RecordingLimiter is the api's keyed limiter of the recordings each
// account sends, configured in internal/app (20 a minute).
const RecordingLimiter = "transcriptions"

// The service's time for one recording (DICTATION_TIMEOUT): long enough
// for a server of one's own without a GPU, and within the operation's 2
// minutes (x-stream in the fragment), the upload included.
const (
	defaultTimeout = time.Minute
	maxTimeout     = 90 * time.Second
)

// Module is the dictation, on the module's schema.
func Module() module.Module {
	return On(func(core module.Core) dictation.Store { return postgres.NewStore(core.Pool, core.Events) })
}

// On is the module on the store newStore builds; wiretest passes its
// in-memory one.
func On(newStore func(module.Core) dictation.Store) module.Module {
	return module.Module{
		Name: Name,
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights(),
			Sealed: []module.Sealed{{Table: "dictation.settings", Column: "sealed_key", RowKey: "id", Key: module.SecretsKey}}},
		// A person sends at most 20 recordings a minute to the speech-to-text
		// service.
		Limits: []module.Limit{{Name: RecordingLimiter, Count: 20, Window: time.Minute}},
		Configure: func(env *module.Env) module.Build {
			timeout := env.Duration("DICTATION_TIMEOUT", defaultTimeout)
			if timeout > maxTimeout {
				env.Fail(redact.Safef("DICTATION_TIMEOUT must be at most %s, got %s", maxTimeout, timeout))
			}
			return func(core module.Core) (module.Provides, error) { return build(core, newStore(core), timeout) }
		},
	}
}

func build(core module.Core, store dictation.Store, timeout time.Duration) (module.Provides, error) {
	if core.Secrets == nil || core.Egress == nil {
		return module.Provides{}, redact.Safe("the dictation needs SECRETS_KEK and the egress client")
	}
	ports := dictation.Ports{
		Store:       store,
		Transcriber: openai.New(core.Egress.Transcriptions(timeout)),
		Sealer:      envelope.NewBox(core.Secrets, sealPurpose), Audit: core.Audit, Logger: core.Logger,
		Demo: core.Identity != nil && core.Identity.Demo(),
	}
	limiter, err := core.LimiterOf(RecordingLimiter)
	if err != nil {
		return module.Provides{}, err
	}
	if limiter != nil { // a nil module.Limiter would be a limiter that is set
		ports.Recordings = limiter
	}
	service := dictation.NewService(ports)
	return module.Provides{
		API:      api.DictationPart{DictationOperations: httpapi.NewHandlers(service)},
		Status:   httpapi.Status,
		Detail:   httpapi.Detail,
		Personal: module.Personal{None: "keeps no recording or text, and who last changed the settings is the audit log's record"},
	}, nil
}
