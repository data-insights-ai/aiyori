// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	kitapp "github.com/bds421/rho-kit/app/v2"
	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/observability/v2/health"
)

// checkHealth asks the local service whether it is ready, for container
// health checks, or with --live only whether the process answers. Ready
// needs PostgreSQL and Redis, whose checks rho-kit makes critical: the
// startup and readiness probes and Compose's healthcheck ask it. Live
// needs nothing outside the process (rho-kit's /health): the liveness
// probe asks it, so an outage of PostgreSQL takes replicas out of
// service instead of restarting them all.
// The internal port speaks mutual TLS like every other, so the probe
// presents the workload's own certificate and expects the server under
// the DNS name that certificate carries.
func checkHealth(flags []string) error {
	path, err := healthPath(flags)
	if err != nil {
		return err
	}
	base, err := kitapp.LoadBaseConfig(8443)
	if err != nil {
		return err
	}
	tlsConfig, err := base.TLS.ClientTLS()
	if err != nil {
		return fmt.Errorf("health client certificate: %w", err)
	}
	if tlsConfig == nil {
		return redact.Safe("health: TLS_CA_CERT, TLS_CERT and TLS_KEY are required")
	}
	leaf := tlsConfig.Certificates[0].Leaf
	if leaf == nil || len(leaf.DNSNames) == 0 {
		return errors.New("health: the workload certificate names no DNS name to expect")
	}
	tlsConfig.ServerName = leaf.DNSNames[0]
	return health.CheckHealth(context.Background(), health.HealthCheckOptions{
		Port: base.Internal.Port,
		Path: path,
		TLS:  tlsConfig,
	})
}

// healthPath is the internal port's path the health role asks: /ready,
// or /health with --live.
func healthPath(flags []string) (string, error) {
	fs := flag.NewFlagSet("health", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	live := fs.Bool("live", false, "ask only whether the process answers")
	if err := fs.Parse(flags); err != nil || fs.NArg() > 0 {
		return "", errors.New("usage: aiyori health [--live]")
	}
	if *live {
		return "/health", nil
	}
	return "/ready", nil
}
