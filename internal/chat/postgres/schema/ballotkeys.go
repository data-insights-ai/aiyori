// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package schema

import (
	"context"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/crypto/v2/envelope"
)

// BallotKeys seals the private keys anonymous sealed polls sign their
// tokens with (docs/reference/anonymous-ballots.md) under SECRETS_KEK,
// each bound to its id, which stays the same from the key's making to the
// poll it is used for. The zero value has no key: only the api signs.
type BallotKeys struct{ box *envelope.Box }

const ballotKeysPurpose = "aiyori/chat/ballot-key/v1"

// ErrNoBallotKeys is a ballot key where SECRETS_KEK is missing (the work
// role).
var ErrNoBallotKeys = redact.Safe("chat: a ballot key needs SECRETS_KEK")

// NewBallotKeys seals the keys under kek; a nil kek has none.
func NewBallotKeys(kek envelope.KEK) BallotKeys {
	if kek == nil {
		return BallotKeys{}
	}
	return BallotKeys{box: envelope.NewBox(kek, ballotKeysPurpose)}
}

// Seal seals the private half of the key id.
func (k BallotKeys) Seal(ctx context.Context, id uuid.UUID, private []byte) ([]byte, error) {
	if k.box == nil {
		return nil, ErrNoBallotKeys
	}
	return k.box.Seal(ctx, private, id.String())
}

// Open opens the private half of the key id.
func (k BallotKeys) Open(ctx context.Context, id uuid.UUID, sealed []byte) ([]byte, error) {
	if k.box == nil {
		return nil, ErrNoBallotKeys
	}
	return k.box.Open(ctx, sealed, id.String())
}
