// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package settings

import (
	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/crypto/v2/envelope/kekstatic"

	"github.com/data-insights-ai/aiyori/internal/app/keyring"
)

// SecretsKEK is the api's key-encryption key. It seals the secrets admins
// configure: sign-on client secrets (docs/explanation/sign-on.md), the GIF provider's key,
// the dictation service's key, the meeting tools' and shared channels'
// secrets and Google apps' client secrets; and the outside services'
// tokens the api uses itself: the built-in connectors' (Google) and the
// meeting feeds'. Each sealed value names the key that wrapped it; a
// rotation moves the key to the older ones, which only open, until
// `aiyori rekey` has re-wrapped everything (deploy/OPERATIONS.md). The
// work role holds only the AI keys' private key (aikeys.go), so it opens
// none of these.
var SecretsKEK = KEKSpec{env: "SECRETS_KEK", older: "SECRETS_KEKS_OLDER", name: "secrets-kek"}

// KEKSpec names a key-encryption key: the variables its key and its older
// keys are read from and the name its key IDs start with.
type KEKSpec struct{ env, older, name string }

// KeyID names key by a hash of it (keyring.ID).
func (s KEKSpec) KeyID(key []byte) string { return keyring.ID(s.name+"-", key) }

// LoadKEK reads the key-encryption key spec names, 64 hexadecimal digits,
// which seals, and its older keys, newest first, one per line, which only
// open what they sealed. In Compose both are secret files
// (deploy/compose/secrets.sh).
func LoadKEK(spec KEKSpec, errs *[]error) envelope.KEK {
	kek, err := spec.load(config.MustGetSecret(spec.env, ""), config.MustGetSecret(spec.older, ""))
	if err != nil {
		*errs = append(*errs, err)
		return nil
	}
	return kek
}

// load builds the KEK from the current key and the older ones. Values
// sealed before keys were named by their hash name the first key
// "<name>-1", which is the oldest key configured, and a release before
// this one keeps sealing so during a rolling deploy: the oldest key opens
// that name too, and rekey re-wraps what still bears it.
func (s KEKSpec) load(current, older string) (*kekstatic.KEK, error) {
	key, err := keyring.Hex(s.env, current)
	if err != nil {
		return nil, err
	}
	kek, err := kekstatic.NewKEK(s.KeyID(key), key)
	if err != nil {
		return nil, err
	}
	keys, err := keyring.Older(s.older, older)
	if err != nil {
		return nil, err
	}
	oldest := key
	for _, oldest = range keys {
		if err := kek.AddKey(s.KeyID(oldest), oldest); err != nil {
			return nil, redact.Safef("%s repeats a key or holds %s", s.older, s.env)
		}
	}
	if err := kek.AddKey(s.name+"-1", oldest); err != nil {
		return nil, err
	}
	return kek, nil
}
