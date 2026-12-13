// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync/atomic"
)

// auditTargetKey keys AuditTarget's hash. KeyAuditTargets sets it at the
// start of the api and the work role from AUDIT_TARGET_KEY, so
// both write one name for one path; until then (tests) it is drawn at
// random, which no path can be guessed under either.
var auditTargetKey atomic.Pointer[[]byte]

func init() {
	key := make([]byte, 32)
	_, _ = rand.Read(key) // crypto/rand.Read never fails (Go 1.24)
	auditTargetKey.Store(&key)
}

// KeyAuditTargets sets the key of AuditTarget's hash.
func KeyAuditTargets(key []byte) { auditTargetKey.Store(&key) }

// AuditTarget is a call's target t as the audit records it, by identifiers
// alone (ADR 0011): a workspace path is a name the model chose, which can
// carry what it read, so only a keyed hash of it stays, enough to tell
// two calls on one file and, under a key only the roles hold, no way to
// try short paths against it.
func AuditTarget(t string) string {
	path, ok := strings.CutPrefix(t, "workspace/")
	if !ok {
		return t
	}
	mac := hmac.New(sha256.New, *auditTargetKey.Load())
	mac.Write([]byte(path))
	return "workspace/" + hex.EncodeToString(mac.Sum(nil)[:8])
}
