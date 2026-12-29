// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package blindtest votes on anonymous sealed polls as a member's device
// does (docs/reference/anonymous-ballots.md), for tests of what the server
// takes. The ciphertext is random bytes: the server cannot tell.
package blindtest

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"slices"
	"testing"
	"uuid"

	"github.com/cloudflare/circl/blindsign/blindrsa"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/polls/blind"
)

// Voter is one member's ballot in the making: its key, and what they keep
// between the request for the token and the ballot.
type Voter struct {
	t               testing.TB
	Channel, Poll   uuid.UUID
	key             ed25519.PrivateKey
	client          blindrsa.Client
	state           blindrsa.State
	prepared, token []byte
	// Digest is of the poll as the voter was shown it: Digest's, unless a
	// test shows them another.
	Digest []byte
	// Blinded is what the server signs.
	Blinded []byte
}

// Digest is the digest a test's poll is posted with.
var Digest = bytes.Repeat([]byte{0xd1}, blind.DigestSize)

// NewVoter prepares a vote on the poll with this public key.
func NewVoter(t testing.TB, public []byte, channel, poll uuid.UUID) *Voter {
	t.Helper()
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	return NewVoterWith(t, public, channel, poll, key)
}

// NewVoterWith prepares a vote with a voter key of the test's own.
func NewVoterWith(t testing.TB, public []byte, channel, poll uuid.UUID, key ed25519.PrivateKey) *Voter {
	t.Helper()
	parsed, err := x509.ParsePKIXPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	v := &Voter{t: t, Channel: channel, Poll: poll, Digest: Digest, key: key}
	if v.client, err = blindrsa.NewClient(blindrsa.SHA384PSSRandomized, parsed.(*rsa.PublicKey)); err != nil {
		t.Fatal(err)
	}
	if v.prepared, err = v.client.Prepare(rand.Reader, blind.Ballot{PollID: poll, Key: v.Key()}.TokenText()); err != nil {
		t.Fatal(err)
	}
	if v.Blinded, v.state, err = v.client.Blind(rand.Reader, v.prepared); err != nil {
		t.Fatal(err)
	}
	return v
}

// Key is the ballot's public key.
func (v *Voter) Key() []byte { return v.key.Public().(ed25519.PublicKey) }

// Request signs the request for the token with the member's device.
func (v *Voter) Request(device ed25519.PrivateKey, generation int32, epoch int64) (signature []byte) {
	r := blind.Request{ChannelID: v.Channel, PollID: v.Poll, Generation: generation, Epoch: epoch, Digest: v.Digest, Blinded: v.Blinded}
	return ed25519.Sign(device, r.Text())
}

// Finish unblinds the server's signature: the voter's token.
func (v *Voter) Finish(signature []byte) {
	v.t.Helper()
	var err error
	if v.token, err = v.client.Finalize(v.state, signature); err != nil {
		v.t.Fatalf("unblind: %v", err)
	}
}

// Ballot is a new ballot with the voter's token.
func (v *Voter) Ballot(revision int32) chat.AnonymousBallot {
	b := chat.AnonymousBallot{
		MessageID: v.Poll, Key: v.Key(), Randomizer: slices.Clone(v.prepared[:blind.RandomizerSize]), Token: slices.Clone(v.token), Revision: revision,
		Nonce: make([]byte, blind.NonceSize), Ciphertext: make([]byte, blind.CiphertextSize),
	}
	_, _ = rand.Read(b.Nonce)
	_, _ = rand.Read(b.Ciphertext)
	return v.Signed(b)
}

// Signed is b signed again by the voter's key, after a test changed it.
func (v *Voter) Signed(b chat.AnonymousBallot) chat.AnonymousBallot {
	b.Signature = ed25519.Sign(v.key, Checked(v.Channel, v.Digest, b).Text())
	return b
}

// Checked is b as the server checks it, on a poll with this digest.
func Checked(channel uuid.UUID, digest []byte, b chat.AnonymousBallot) blind.Ballot {
	return blind.Ballot{
		ChannelID: channel, PollID: b.MessageID, Digest: digest, Key: b.Key, Randomizer: b.Randomizer, Token: b.Token,
		Revision: b.Revision, Nonce: b.Nonce, Ciphertext: b.Ciphertext, Signature: b.Signature,
	}
}
