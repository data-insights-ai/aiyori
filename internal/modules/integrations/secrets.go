// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"encoding/base64"
	"fmt"
	"io"

	"github.com/bds421/rho-kit/security/v2/apikey"
)

// TokenPrefix starts every incoming webhook token, so secret scanners
// can find leaked ones.
const TokenPrefix = "omh_"

// newToken returns an incoming webhook's token and its hash.
func newToken(random io.Reader) (string, []byte, error) {
	raw := make([]byte, 32)
	if _, err := io.ReadFull(random, raw); err != nil {
		return "", nil, fmt.Errorf("random token: %w", err)
	}
	token := TokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	sum := apikey.Hash(token) // SHA-256, as every token of ours is stored
	return token, sum[:], nil
}
