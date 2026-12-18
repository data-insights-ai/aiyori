// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"encoding/hex"

	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/redact"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// keyAuditTargets keys the hash of workspace paths in the audit
// (runs.AuditTarget) with AUDIT_TARGET_KEY, which the api and the work
// role both hold, so both write one name for one path. It is not the
// chain key, which only the api holds (ADR 0011); a new key names paths
// anew. The roles start only with it (auditing.RequireTargetKey); without
// it (a test) the hash keeps its random one.
func keyAuditTargets(env *module.Env) {
	raw := config.MustGetSecret("AUDIT_TARGET_KEY", "")
	if raw == "" {
		return
	}
	key, err := hex.DecodeString(raw)
	if err != nil || len(key) < 32 {
		env.Fail(redact.Safe("AUDIT_TARGET_KEY: not a key of at least 32 bytes in hex"))
		return
	}
	runs.KeyAuditTargets(key)
}
