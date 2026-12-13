// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the agents module's composition root
// (docs/adr/0018-feature-modules.md): it returns the A2A and AG-UI
// endpoints as the module's Endpoint, built on the api's operations, which
// the api mounts on the routes of the module's fragment. Only the module
// list in internal/app imports it.
package wire

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/agents"
	"github.com/data-insights-ai/aiyori/internal/modules/agents/internal/httpapi"
)

// The endpoints' bounds. SendMessage waits up to wait for an answer,
// within the api's request timeout; a run streams within its x-stream
// timeout. An answer that changed is read again after followEvery, one
// that did not ever more seldom up to followMax; at most maxFollows are
// followed at once, and maxFollowsPerKey of one API key. A request carries
// a message's text as posting one does: maxRequest is the x-body-limit of
// the fragment's endpoints (module_test.go compares).
const (
	wait             = 20 * time.Second
	followEvery      = 250 * time.Millisecond
	followMax        = 2 * time.Second
	maxFollows       = 64
	maxFollowsPerKey = 8
	maxRequest       = 256 << 10
)

// Module is the A2A and AG-UI endpoints; they keep nothing.
func Module() module.Module {
	return module.Module{
		Name:      agents.ModuleName,
		Configure: func(*module.Env) module.Build { return build },
		Commands: []module.Command{{
			Name: "a2a-surface", Quiet: true,
			Usage: "write an assistant's agent card, which make api-breaking compares with the last release's, to the file named (make generate)",
			Run: func(_ context.Context, _ *module.Env, _ module.CommandCore, args []string) error {
				if len(args) != 1 {
					return errors.New("usage: a2a-surface <file>")
				}
				return httpapi.WriteCardSurface(args[0])
			},
		}},
	}
}

func build(core module.Core) (module.Provides, error) {
	if core.PublicURL == nil {
		return module.Provides{}, errors.New("agents: the cards need the workspace's PublicURL")
	}
	public := core.PublicURL.Scheme + "://" + core.PublicURL.Host
	return module.Provides{
		Personal: module.Personal{None: "the endpoints post and read as the API key's account through the API; they keep nothing themselves"},
		Endpoint: &module.Endpoint{
			Name: "the A2A and AG-UI endpoints",
			Serve: func(c module.Calls) (http.Handler, error) {
				return httpapi.New(c.Operations, httpapi.Settings{
					PublicURL: public, Wait: wait, FollowEvery: followEvery, FollowMax: followMax,
					MaxFollows: maxFollows, MaxFollowsPerKey: maxFollowsPerKey,
					MaxDepth: chat.MaxAgentDepth, MaxRequest: maxRequest, Logger: core.Logger,
				})
			},
		},
	}, nil
}
