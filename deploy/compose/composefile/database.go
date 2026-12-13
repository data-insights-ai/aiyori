// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package composefile

import (
	"errors"
	"strings"
)

// DatabaseURLProblems is what breaks the rule every workload's DATABASE_URL
// keeps, on Compose and on Kubernetes (ADR 0004): verified TLS against the
// internal CA, a client certificate from the DSN exactly when the workload
// certificate (TLS_CERT, reloaded on every handshake) is unset, and no
// password. env is the workload's environment; one without DATABASE_URL
// has none.
func DatabaseURLProblems(env map[string]string) []error {
	dsn, ok := env["DATABASE_URL"]
	if !ok {
		return nil
	}
	var problems []error
	for _, part := range []string{"sslmode=verify-full", "sslrootcert="} {
		if !strings.Contains(dsn, part) {
			problems = append(problems, errors.New("DATABASE_URL lacks "+part))
		}
	}
	_, workload := env["TLS_CERT"]
	for _, key := range []string{"TLS_KEY", "TLS_CA_CERT"} {
		if _, ok := env[key]; workload && !ok {
			problems = append(problems, errors.New("TLS_CERT without "+key))
		}
	}
	if fromDSN := strings.Contains(dsn, "sslcert=") && strings.Contains(dsn, "sslkey="); workload == fromDSN {
		problems = append(problems, errors.New("DATABASE_URL must name a client certificate exactly when TLS_CERT is unset"))
	}
	if strings.Contains(dsn, "password") {
		problems = append(problems, errors.New("DATABASE_URL carries a password; logins use certificates"))
	}
	return problems
}
