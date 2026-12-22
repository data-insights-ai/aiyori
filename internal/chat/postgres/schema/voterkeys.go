// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package schema

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/crypto/v2/envelope"
)

// VoterKeys key an open anonymous poll's votes (docs/explanation/documents-and-polls.md): each under
// HMAC-SHA256 of the voter's id with the poll's secret, which the
// database keeps only sealed under SECRETS_KEK, bound to the poll, so no
// row names a voter while the poll is open. A database file, its WAL or
// a base backup alone derives no key; closing derives the voters and
// deletes the secret, after which nothing does. The zero value has no
// key: only the api, which holds SECRETS_KEK, files, finds or erases a
// vote.
type VoterKeys struct{ box *envelope.Box }

// voterKeysPurpose names what the secrets are sealed for; rekey re-wraps
// them under a new SECRETS_KEK without opening them.
const voterKeysPurpose = "aiyori/chat/poll-secret/v1"

// secretSize is the bytes of a poll's secret: a key derived from it is
// as hard to guess as a SHA-256 MAC.
const secretSize = 32

// ErrNoVoterKeys is a changeable anonymous vote, or an erasure, where
// SECRETS_KEK is missing (the work role).
var ErrNoVoterKeys = redact.Safe("chat: an anonymous poll's voter keys need SECRETS_KEK")

// NewVoterKeys seals the polls' secrets under kek; a nil kek has none.
func NewVoterKeys(kek envelope.KEK) VoterKeys {
	if kek == nil {
		return VoterKeys{}
	}
	return VoterKeys{box: envelope.NewBox(kek, voterKeysPurpose)}
}

// Held reports whether k holds SECRETS_KEK, as the api's store does.
func (k VoterKeys) Held() bool { return k.box != nil }

// NewSecret is a new secret for the poll of messageID, sealed.
func (k VoterKeys) NewSecret(ctx context.Context, messageID uuid.UUID) ([]byte, error) {
	if k.box == nil {
		return nil, ErrNoVoterKeys
	}
	secret := make([]byte, secretSize)
	_, _ = rand.Read(secret)
	return k.box.Seal(ctx, secret, messageID.String())
}

// Key is userID's key on the poll of messageID, whose secret is sealed.
func (k VoterKeys) Key(ctx context.Context, messageID uuid.UUID, sealed []byte, userID uuid.UUID) ([]byte, error) {
	if k.box == nil {
		return nil, ErrNoVoterKeys
	}
	secret, err := k.box.Open(ctx, sealed, messageID.String())
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write(userID[:])
	return mac.Sum(nil), nil
}
