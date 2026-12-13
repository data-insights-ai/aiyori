// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"strings"
	"testing"
	"time"
)

// An operator's command (audit-verify, audit-cut, a module's command on the
// api's core) runs as the api's login, whose statements end after a minute
// (deploy/compose/postgres/init.sql); audit-verify reads the whole chain in
// one statement, so a command's connections lift that to commandTimeout.
func TestCommandsOutlastTheAPIsStatementTimeout(t *testing.T) {
	cfg := commandDatabase("host=postgres", nil)
	if cfg.PrepareConn == nil {
		t.Fatal("a command's connections keep the api login's statement timeout")
	}
	if commandTimeout < 15*time.Minute {
		t.Errorf("commandTimeout %s is shorter than the work role's", commandTimeout)
	}
	if want := "SET statement_timeout = '60min'; SET transaction_timeout = '60min'"; commandSession != want {
		t.Errorf("commandSession %q, want %q", commandSession, want)
	}
}

// The health role asks readiness, which needs PostgreSQL and Redis, for
// the startup and readiness probes, and with --live only whether the
// process answers, for the liveness probe: an outage of the database must
// not make the kubelet restart every replica.
func TestTheHealthRoleAsksReadinessOrWithLiveOnlyTheProcess(t *testing.T) {
	for flags, want := range map[string]string{"": "/ready", "--live": "/health", "-live": "/health"} {
		got, err := healthPath(strings.Fields(flags))
		if err != nil || got != want {
			t.Errorf("health %s asks %q (%v), want %q", flags, got, err, want)
		}
	}
	for _, flags := range [][]string{{"--ready"}, {"live"}} {
		if _, err := healthPath(flags); err == nil {
			t.Errorf("health %v was taken", flags)
		}
	}
}
