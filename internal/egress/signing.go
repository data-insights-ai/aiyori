// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package egress

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/bds421/rho-kit/crypto/v2/signing"
	"github.com/bds421/rho-kit/security/v2/apikey"
)

// The headers of every signed request (webhooks, commands, shared
// channels). The signature is "sha256=" and the hex HMAC-SHA256 of
// "<timestamp>.<body>" with the receiver's secret.
const (
	HeaderSignature = "X-Aiyori-Signature"
	HeaderTimestamp = "X-Aiyori-Timestamp"
	HeaderDelivery  = "X-Aiyori-Delivery"
)

// ReplayWindow is how old a signed request a receiver should accept.
const ReplayWindow = 5 * time.Minute

// MinKeyLength is the least the key the signing secrets are derived from
// (INTEGRATION_KEY) may have.
const MinKeyLength = 32

const saltLength = 16

// NewSalt draws the salt a signing secret is derived from.
func NewSalt(random io.Reader) ([]byte, error) {
	salt := make([]byte, saltLength)
	if _, err := io.ReadFull(random, salt); err != nil {
		return nil, fmt.Errorf("random salt: %w", err)
	}
	return salt, nil
}

// SecretOf derives a signing secret from the key and a salt, so a copy of
// the database holds no secret. A new salt is a new secret.
func SecretOf(key, salt []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("aiyori integration signing secret v1\x00"))
	mac.Write(salt)
	return "omsec_" + hex.EncodeToString(mac.Sum(nil))
}

// Signed is the headers of a JSON body signed with secret at now (rho-kit
// crypto/signing), naming the delivery, so receivers deduplicate.
func Signed(secret string, body []byte, now func() time.Time, deliveryID string) (map[string]string, error) {
	signer := signing.NewSigner(signing.WithClock(now))
	signature, ts, err := signer.Sign(signing.NewSecret([]byte(secret)), body)
	if err != nil {
		return nil, fmt.Errorf("sign: %w", err)
	}
	return map[string]string{
		"Content-Type":  "application/json",
		HeaderSignature: signature,
		HeaderTimestamp: strconv.FormatInt(ts, 10),
		HeaderDelivery:  deliveryID,
	}, nil
}

// ErrBadSignature: a request's signature is wrong, malformed or outside
// the replay window.
var ErrBadSignature = errors.New("egress: bad signature")

// Verify checks a signed request as a receiver should: the timestamp
// within ReplayWindow of now, the signature compared in constant time.
// Receivers written in Go can use it; others follow the same rule.
func Verify(secret string, body []byte, timestamp, signature string, now time.Time) error {
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return fmt.Errorf("%w: timestamp", ErrBadSignature)
	}
	signer := signing.NewSigner(signing.WithClock(func() time.Time { return now }))
	if err := signer.Verify(signing.NewSecret([]byte(secret)), body, ts, signature, ReplayWindow); err != nil {
		return fmt.Errorf("%w: %w", ErrBadSignature, err)
	}
	return nil
}

// TokenMatches tells, in constant time, whether token is the one hash was
// stored for (rho-kit apikey.Hash, SHA-256): an incoming webhook's token,
// a share's invitation code.
func TokenMatches(token string, hash []byte) bool {
	sum := apikey.Hash(token)
	return len(hash) == sha256.Size && subtle.ConstantTimeCompare(sum[:], hash) == 1
}
