// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package progress

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
)

// The bounds of a stored confirmation's columns (migration 00001 and
// 00017), as PostgreSQL measures them (StoredBytes).
const (
	// MaxStoredCall bounds a call that waits, and its ask.
	MaxStoredCall = 32 << 10
	// MaxStoredTurns bounds the rounds kept with an answer.
	MaxStoredTurns = 1 << 20
)

// StoredBytes is how long v is as the text of a jsonb value, which has a
// space after each colon and comma; what cannot be encoded fits nowhere.
func StoredBytes(v any) int {
	raw, err := json.Marshal(v, jsontext.SpaceAfterColon(true), jsontext.SpaceAfterComma(true))
	if err != nil {
		return math.MaxInt
	}
	return len(raw)
}
