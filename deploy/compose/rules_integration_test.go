// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package compose_test

import (
	"path/filepath"
	"testing"
)

// The alerts fire on what is missing as on what is down, and stay quiet on
// a healthy host and a cluster: promtool of the stack's own Prometheus
// evaluates rules.yml against the series of prometheus/rules_test.yml.
func TestAlertRulesFire(t *testing.T) {
	dir, err := filepath.Abs("prometheus")
	if err != nil {
		t.Fatal(err)
	}
	docker(t, "run", "--rm", "--network", "none", "-v", dir+":/rules:ro", "--entrypoint", "promtool",
		load(t).Services["prometheus"].Image, "test", "rules", "/rules/rules_test.yml")
}
