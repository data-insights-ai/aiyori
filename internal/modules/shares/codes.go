// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares

import (
	"encoding/base64"
	"fmt"
	"io"
	"strings"
	"uuid"

	"github.com/bds421/rho-kit/security/v2/apikey"
)

// ShareCodePrefix starts every shared channel's invitation code.
const ShareCodePrefix = "omshare_"

// newShareCode returns an invitation's code and its hash. The code holds
// the share's id, so the inviting side finds it without a search, and 32
// random bytes.
func newShareCode(random io.Reader, shareID uuid.UUID) (string, []byte, error) {
	raw := make([]byte, 16+32)
	copy(raw, shareID[:])
	if _, err := io.ReadFull(random, raw[16:]); err != nil {
		return "", nil, fmt.Errorf("random code: %w", err)
	}
	code := ShareCodePrefix + base64.RawURLEncoding.EncodeToString(raw)
	sum := apikey.Hash(code)
	return code, sum[:], nil
}

// shareOfCode is the share id a code names.
func shareOfCode(code string) (uuid.UUID, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(code, ShareCodePrefix))
	if !strings.HasPrefix(code, ShareCodePrefix) || err != nil || len(raw) != 16+32 {
		return uuid.UUID{}, false
	}
	return uuid.UUID(raw[:16]), true
}
