// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package settings

import (
	"crypto/hpke"
	"encoding/pem"
	"strings"

	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/crypto/v2/envelope/kekhpke"

	"github.com/data-insights-ai/aiyori/internal/app/keyring"
)

// The AI keys' key pair (docs/explanation/assistants.md#who-pays): the api seals the AI provider keys and
// the remote connectors' tokens with the public key (AI_KEYS_PUBLIC_KEY)
// and cannot open them; the work role, which calls the providers and the
// connectors, opens them with the private key (AI_KEYS_PRIVATE_KEY). Both
// are X25519 keys in PEM that secrets.sh makes with openssl; HPKE wraps
// each value's data key (rho-kit crypto/envelope/kekhpke). The private
// keys before a rotation (AI_KEYS_PRIVATE_KEYS_OLDER) and the symmetric
// AI_KEYS_KEK this pair replaced (with AI_KEYS_KEKS_OLDER) only open what
// they sealed, until `aiyori rekey` has moved it under the current key.
const (
	aiKeysPublic      = "AI_KEYS_PUBLIC_KEY"
	aiKeysPrivate     = "AI_KEYS_PRIVATE_KEY"
	aiKeysPrivateOld  = "AI_KEYS_PRIVATE_KEYS_OLDER"
	aiKeysIDPrefix    = "ai-keys-hpke-"
	aiKeysNotAKeyText = "must be an X25519 key in PEM (secrets.sh creates it)"
)

// formerAIKeysKEK is the symmetric key-encryption key the key pair
// replaced; it and its older keys only open.
var formerAIKeysKEK = KEKSpec{env: "AI_KEYS_KEK", older: "AI_KEYS_KEKS_OLDER", name: "ai-keys-kek"}

// aiKeyID names a key of the pair by a hash of its public key, which the
// api and the work role both know.
func aiKeyID(pub hpke.PublicKey) string { return keyring.ID(aiKeysIDPrefix, pub.Bytes()) }

// LoadAIKeysSealer is the api's AI keys KEK: the public key, which seals
// and opens nothing.
func LoadAIKeysSealer(errs *[]error) envelope.KEK {
	kek, err := aiKeysSealer(config.MustGetSecret(aiKeysPublic, ""))
	if err != nil {
		*errs = append(*errs, err)
		return nil
	}
	return kek
}

func aiKeysSealer(text string) (*kekhpke.Sealer, error) {
	pub, err := kekhpke.ParsePublicKeyPEM([]byte(text))
	if err != nil {
		return nil, redact.Safef("%s %s", aiKeysPublic, aiKeysNotAKeyText)
	}
	return kekhpke.NewSealer(aiKeyID(pub), pub)
}

// LoadAIKeysOpener is the AI keys KEK of the work role and rekey: the
// private key, which seals and opens, its older ones and the former
// symmetric keys, which only open.
func LoadAIKeysOpener(errs *[]error) envelope.KEK {
	kek, err := aiKeysOpener(config.MustGetSecret(aiKeysPrivate, ""), config.MustGetSecret(aiKeysPrivateOld, ""),
		config.MustGetSecret(formerAIKeysKEK.env, ""), config.MustGetSecret(formerAIKeysKEK.older, ""))
	if err != nil {
		*errs = append(*errs, err)
		return nil
	}
	return kek
}

func aiKeysOpener(current, older, former, formerOlder string) (envelope.KEK, error) {
	priv, err := kekhpke.ParsePrivateKeyPEM([]byte(current))
	if err != nil {
		return nil, redact.Safef("%s %s", aiKeysPrivate, aiKeysNotAKeyText)
	}
	kek, err := kekhpke.NewKEK(aiKeyID(priv.PublicKey()), priv)
	if err != nil {
		return nil, err
	}
	keys, err := olderPrivateKeys(older)
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		if err := kek.AddKey(aiKeyID(k.PublicKey()), k); err != nil {
			return nil, redact.Safef("%s repeats a key or holds %s", aiKeysPrivateOld, aiKeysPrivate)
		}
	}
	if none(former) {
		return kek, nil
	}
	symmetric, err := formerAIKeysKEK.load(former, formerOlder)
	if err != nil {
		return nil, err
	}
	return envelope.WithOlder(kek, symmetric), nil
}

// FormerAIKeysKEK is the symmetric key the AI keys' pair replaced, for
// rekey to open what it sealed under another key (the tokens the api
// opens moved under SECRETS_KEK); nil when none is configured.
func FormerAIKeysKEK(errs *[]error) envelope.KEK {
	former := config.MustGetSecret(formerAIKeysKEK.env, "")
	if none(former) {
		return nil
	}
	kek, err := formerAIKeysKEK.load(former, config.MustGetSecret(formerAIKeysKEK.older, ""))
	if err != nil {
		*errs = append(*errs, err)
		return nil
	}
	return kek
}

// olderPrivateKeys reads the PEM private keys of value, newest first;
// empty or keyring.None is none.
func olderPrivateKeys(value string) ([]hpke.PrivateKey, error) {
	if none(value) {
		return nil, nil
	}
	var keys []hpke.PrivateKey
	rest := []byte(value)
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		k, err := kekhpke.ParsePrivateKeyPEM(pem.EncodeToMemory(block))
		if err != nil {
			return nil, redact.Safef("%s %s, one after another", aiKeysPrivateOld, aiKeysNotAKeyText)
		}
		keys = append(keys, k)
	}
	if len(keys) == 0 || strings.TrimSpace(string(rest)) != "" {
		return nil, redact.Safe(aiKeysPrivateOld + " " + aiKeysNotAKeyText + ", one after another")
	}
	return keys, nil
}

func none(value string) bool {
	v := strings.TrimSpace(value)
	return v == "" || v == keyring.None
}

// CheckAIKeysPair fails when the api's public key is not the work role's
// private key's: the api would seal what no role opens. rekey checks it
// before the api and the work role start, as it holds both.
func CheckAIKeysPair(opener envelope.KEK, errs *[]error) {
	sealer := LoadAIKeysSealer(errs)
	if sealer == nil || opener == nil {
		return
	}
	if sealer.KeyID() != opener.KeyID() {
		*errs = append(*errs, redact.Safef("%s is not the public key of %s: the api would seal what the work role cannot open", aiKeysPublic, aiKeysPrivate))
	}
}
