// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package keyring reads the 32-byte keys of the secret settings: a key as
// 64 hexadecimal digits, the list of a key's older keys, and the name of a
// key by a hash of it. The audit chain's keys (internal/app/auditing) and
// the key-encryption keys (internal/app/settings) share it, so an operator
// rotates both the same way (deploy/OPERATIONS.md).
package keyring

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/bds421/rho-kit/core/v2/redact"
)

// None is the value of an empty list of older keys in a secret store that
// refuses an empty value.
const None = "none"

// Hex decodes the key variable holds as 64 hexadecimal digits.
func Hex(variable, value string) ([]byte, error) {
	key, err := hex.DecodeString(value)
	if err != nil || len(key) != 32 {
		return nil, redact.Safef("%s must be 64 hexadecimal digits (32 bytes, secrets.sh creates it)", variable)
	}
	return key, nil
}

// Older decodes the older keys variable holds, newest first, one per
// line; empty or None is none.
func Older(variable, value string) ([][]byte, error) {
	if strings.TrimSpace(value) == None {
		return nil, nil
	}
	var keys [][]byte
	for line := range strings.FieldsSeq(value) {
		key, err := Hex(variable, line)
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, nil
}

// ID names key by prefix and a hash of it, so an operator rotates by
// replacing the secret alone and the name never reveals the key.
func ID(prefix string, key []byte) string {
	sum := sha256.Sum256(key)
	return prefix + hex.EncodeToString(sum[:6])
}
