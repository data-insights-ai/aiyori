// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package blind is what the server computes for an anonymous poll of an
// end-to-end encrypted channel (docs/reference/anonymous-ballots.md): the
// poll's RSA key, the blind signature of a member's token request
// (RFC 9474, RSABSSA-SHA384-PSS-Randomized, by cloudflare/circl), and the
// checks of a request, a token and a ballot. The texts signed here are the
// ones the browser signs (web/src/features/encryption/crypto/anonymous);
// testdata/vectors.json holds both to the same bytes.
package blind

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"uuid"

	"github.com/cloudflare/circl/blindsign/blindrsa"
)

// Sizes of the protocol in bytes.
const (
	// KeyBits is the RSA modulus: 128-bit security until 2030 and beyond
	// (NIST SP 800-57), as the token must hold until the poll closes.
	KeyBits = 3072
	// TokenSize is a blinded message, a blind signature and a token.
	TokenSize = KeyBits / 8
	// RandomizerSize is the prefix PrepareRandomize adds (RFC 9474, 4.1).
	RandomizerSize = 32
	// DigestSize is a poll's digest, HMAC-SHA256 under a key of the group.
	DigestSize = 32
	// NonceSize and CiphertextSize are a ballot's: the choice padded to 256
	// bytes with AES-GCM's tag, so its length tells no choice.
	NonceSize      = 12
	CiphertextSize = 256 + 16
)

// ErrInvalid is a request, token or ballot that does not verify.
var ErrInvalid = errors.New("blind: does not verify")

// NewKey makes a poll's key: the private half in PKCS #8, the public one
// as SubjectPublicKeyInfo.
func NewKey() (private, public []byte, err error) {
	key, err := rsa.GenerateKey(rand.Reader, KeyBits)
	if err != nil {
		return nil, nil, fmt.Errorf("blind: make a key: %w", err)
	}
	if private, err = x509.MarshalPKCS8PrivateKey(key); err != nil {
		return nil, nil, fmt.Errorf("blind: encode the key: %w", err)
	}
	if public, err = x509.MarshalPKIXPublicKey(&key.PublicKey); err != nil {
		return nil, nil, fmt.Errorf("blind: encode the key: %w", err)
	}
	return private, public, nil
}

// Sign signs a blinded message with a poll's private key (RFC 9474, 4.3).
func Sign(private, blinded []byte) ([]byte, error) {
	parsed, err := x509.ParsePKCS8PrivateKey(private)
	if err != nil {
		return nil, fmt.Errorf("blind: read the key: %w", err)
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("blind: the key is no RSA key")
	}
	signature, err := blindrsa.NewSigner(key).BlindSign(blinded)
	if err != nil {
		return nil, fmt.Errorf("%w: blinded message: %w", ErrInvalid, err)
	}
	return signature, nil
}

// Request is a member's request for their token on a poll.
type Request struct {
	ChannelID, PollID uuid.UUID
	Generation        int32
	Epoch             int64
	// Digest is what the device made of the poll it was shown.
	Digest  []byte
	Blinded []byte
}

// Text is what the member's device signs. Its first line, as those of the
// other texts here, is one no MLS structure and no ballot of an open poll
// starts with.
func (r Request) Text() []byte {
	enc := base64.StdEncoding.EncodeToString
	return fmt.Appendf(nil, "aiyori ballot token request\n%s\n%s\n%s\n%d:%d\n%s",
		r.ChannelID, r.PollID, enc(r.Digest), r.Generation, r.Epoch, enc(r.Blinded))
}

// Check verifies the request's signature by the device with this key.
func (r Request) Check(deviceKey, signature []byte) error {
	if len(r.Digest) != DigestSize || len(r.Blinded) != TokenSize || !verified(deviceKey, r.Text(), signature) {
		return ErrInvalid
	}
	return nil
}

// Ballot is a ballot with the token it is cast with, and the digest of its
// poll, which it does not carry itself.
type Ballot struct {
	ChannelID, PollID uuid.UUID
	Digest            []byte
	Key               []byte
	Randomizer        []byte
	Token             []byte
	Revision          int32
	Nonce             []byte
	Ciphertext        []byte
	Signature         []byte
}

// TokenText is the message the token signs: this key's, on this poll.
func (b Ballot) TokenText() []byte {
	return fmt.Appendf(nil, "aiyori ballot token\n%s\n%s", b.PollID, base64.StdEncoding.EncodeToString(b.Key))
}

// Text is what the ballot's own key signs.
func (b Ballot) Text() []byte {
	enc := base64.StdEncoding.EncodeToString
	return fmt.Appendf(nil, "aiyori anonymous ballot\n%s\n%s\n%s\n%s\n%d\n%s\n%s",
		b.ChannelID, b.PollID, enc(b.Digest), enc(b.Key), b.Revision, enc(b.Nonce), enc(b.Ciphertext))
}

// Check verifies the ballot against the poll's public key: every field of
// its size, the token a signature of the ballot's key on this poll, and
// the ballot signed by that key.
func (b Ballot) Check(public []byte) error {
	if len(b.Randomizer) != RandomizerSize || len(b.Token) != TokenSize || len(b.Nonce) != NonceSize ||
		len(b.Ciphertext) != CiphertextSize || b.Revision < 1 {
		return ErrInvalid
	}
	parsed, err := x509.ParsePKIXPublicKey(public)
	if err != nil {
		return fmt.Errorf("blind: read the key: %w", err)
	}
	key, ok := parsed.(*rsa.PublicKey)
	if !ok {
		return errors.New("blind: the key is no RSA key")
	}
	verifier, err := blindrsa.NewVerifier(blindrsa.SHA384PSSRandomized, key)
	if err != nil {
		return fmt.Errorf("blind: %w", err)
	}
	if verifier.Verify(slices.Concat(b.Randomizer, b.TokenText()), b.Token) != nil || smallOrder(b.Key) || !verified(b.Key, b.Text(), b.Signature) {
		return ErrInvalid
	}
	return nil
}

// smallOrder reports whether an Ed25519 key is a point of order 8 or less:
// signatures by such a key hold for texts nobody signed, so a ballot of it
// is nobody's. The server refuses it, as browsers differ from other
// Ed25519 code here: Chromium, WebKit and Firefox accept such a key. The
// standard library exposes no Edwards arithmetic, but X25519 refuses such a
// point: its scalars are multiples of 8, and the point's u is
// (1 + y) / (1 - y).
func smallOrder(key []byte) bool {
	if len(key) != ed25519.PublicKeySize {
		return false // no key: verified refuses it
	}
	y := bytes.Clone(key)
	y[len(y)-1] &= 0x7f // the sign of x
	slices.Reverse(y)
	p := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(19))
	n := new(big.Int).SetBytes(y)
	divisor := new(big.Int).ModInverse(new(big.Int).Sub(big.NewInt(1), n), p)
	if divisor == nil {
		return true // y = 1, the identity
	}
	u := n.Add(n, big.NewInt(1))
	u.Mod(u.Mul(u, divisor), p)
	encoded := u.FillBytes(make([]byte, 32))
	slices.Reverse(encoded)
	point, err := ecdh.X25519().NewPublicKey(encoded)
	if err != nil {
		return true
	}
	_, err = anyScalar.ECDH(point)
	return err != nil
}

// anyScalar is no secret: every X25519 scalar takes a point of small order
// to zero.
var anyScalar = func() *ecdh.PrivateKey {
	k, err := ecdh.X25519().NewPrivateKey(make([]byte, 32))
	if err != nil {
		panic(err) // 32 bytes are always a scalar
	}
	return k
}()

func verified(key, text, signature []byte) bool {
	return len(key) == ed25519.PublicKeySize && ed25519.Verify(key, text, signature)
}
