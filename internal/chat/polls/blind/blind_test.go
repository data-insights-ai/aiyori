// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package blind_test

import (
	"bytes"
	"crypto/ed25519"
	"encoding/binary"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"os"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/polls/blind"
	"github.com/data-insights-ai/aiyori/internal/chat/polls/blind/blindtest"
)

// vectors are a request and a ballot the web app's code made, with a token
// this package's Sign signed blindly for it.
type vectors struct {
	ChannelID, PollID uuid.UUID
	Digest            []byte
	PublicKey         []byte
	Request           struct {
		RequestVerifiesWith []byte // the device's public key
		Generation          int32
		Epoch               int64
		Blinded, Signature  []byte
	}
	Ballot struct {
		BallotVerifiesWith             []byte // the voter key, public
		Randomizer, UnblindedSignature []byte // the token
		Revision                       int32
		Nonce, Ciphertext, Signature   []byte
	}
}

func readVectors(t *testing.T) (v vectors, r blind.Request, b blind.Ballot) {
	t.Helper()
	raw, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &v, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	r = blind.Request{
		ChannelID: v.ChannelID, PollID: v.PollID, Generation: v.Request.Generation, Epoch: v.Request.Epoch,
		Digest: v.Digest, Blinded: v.Request.Blinded,
	}
	c := v.Ballot
	b = blind.Ballot{
		ChannelID: v.ChannelID, PollID: v.PollID, Digest: v.Digest, Key: c.BallotVerifiesWith, Randomizer: c.Randomizer, Token: c.UnblindedSignature,
		Revision: c.Revision, Nonce: c.Nonce, Ciphertext: c.Ciphertext, Signature: c.Signature,
	}
	return v, r, b
}

func TestTheBrowsersRequestAndBallotVerify(t *testing.T) {
	t.Parallel()
	v, r, b := readVectors(t)
	if err := r.Check(v.Request.RequestVerifiesWith, v.Request.Signature); err != nil {
		t.Errorf("request: %v", err)
	}
	if err := b.Check(v.PublicKey); err != nil {
		t.Errorf("ballot: %v", err)
	}
}

// Every field is bound: a request or ballot with one changed is none.
func TestAChangedRequestOrBallotDoesNotVerify(t *testing.T) {
	t.Parallel()
	v, request, ballot := readVectors(t)
	flipped := func(b []byte) []byte {
		out := bytes.Clone(b)
		out[len(out)/2] ^= 1
		return out
	}
	other := uuid.NewV7()
	for name, change := range map[string]func(*blind.Request){
		"channel": func(r *blind.Request) { r.ChannelID = other }, "poll": func(r *blind.Request) { r.PollID = other },
		"generation": func(r *blind.Request) { r.Generation++ }, "epoch": func(r *blind.Request) { r.Epoch++ },
		"digest": func(r *blind.Request) { r.Digest = flipped(r.Digest) }, "no digest": func(r *blind.Request) { r.Digest = nil },
		"blinded": func(r *blind.Request) { r.Blinded = flipped(r.Blinded) }, "short": func(r *blind.Request) { r.Blinded = r.Blinded[1:] },
	} {
		r := request
		change(&r)
		if err := r.Check(v.Request.RequestVerifiesWith, v.Request.Signature); !errors.Is(err, blind.ErrInvalid) {
			t.Errorf("request, %s: %v", name, err)
		}
	}
	for name, change := range map[string]func(*blind.Ballot){
		"channel": func(b *blind.Ballot) { b.ChannelID = other }, "poll": func(b *blind.Ballot) { b.PollID = other },
		"digest": func(b *blind.Ballot) { b.Digest = flipped(b.Digest) },
		"key":    func(b *blind.Ballot) { b.Key = flipped(b.Key) }, "no key": func(b *blind.Ballot) { b.Key = nil },
		"randomizer": func(b *blind.Ballot) { b.Randomizer = flipped(b.Randomizer) },
		"token":      func(b *blind.Ballot) { b.Token = flipped(b.Token) }, "revision": func(b *blind.Ballot) { b.Revision++ },
		"nonce": func(b *blind.Ballot) { b.Nonce = flipped(b.Nonce) }, "signature": func(b *blind.Ballot) { b.Signature = flipped(b.Signature) },
		"ciphertext": func(b *blind.Ballot) { b.Ciphertext = flipped(b.Ciphertext) },
	} {
		b := ballot
		change(&b)
		if err := b.Check(v.PublicKey); !errors.Is(err, blind.ErrInvalid) {
			t.Errorf("ballot, %s: %v", name, err)
		}
	}
}

// A voter key of small order signs what nobody signed, so it has no ballot,
// however it is written.
func TestABallotOfASmallOrderKeyDoesNotVerify(t *testing.T) {
	t.Parallel()
	private, public, err := blind.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	for name, encoded := range map[string]string{
		"identity":                "0100000000000000000000000000000000000000000000000000000000000000",
		"identity, not canonical": "eeffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f",
		"order 2":                 "ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f",
		"order 4":                 "0000000000000000000000000000000000000000000000000000000000000000",
		"order 8":                 "26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc05",
		"order 8, the other sign": "26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc85",
	} {
		key, err := hex.DecodeString(encoded)
		if err != nil {
			t.Fatal(err)
		}
		channel := uuid.NewV7()
		v := blindtest.NewVoterWith(t, public, channel, uuid.NewV7(), append(make(ed25519.PrivateKey, ed25519.SeedSize), key...))
		signed, err := blind.Sign(private, v.Blinded)
		if err != nil {
			t.Fatal(err)
		}
		v.Finish(signed)
		b := blindtest.Checked(channel, v.Digest, v.Ballot(1))
		// R the identity and S zero: a signature for one text in eight or
		// more, found without any private key.
		b.Signature = append([]byte{1}, make([]byte, ed25519.SignatureSize-1)...)
		for i := 0; !ed25519.Verify(key, b.Text(), b.Signature); i++ {
			if i == 1000 {
				t.Fatalf("%s: no forgery found; the test shows nothing", name)
			}
			binary.BigEndian.PutUint32(b.Nonce, uint32(i))
		}
		if err := b.Check(public); !errors.Is(err, blind.ErrInvalid) {
			t.Errorf("%s: %v, want refused", name, err)
		}
	}
}

// Two votes by the same member blind to messages of no relation, and a
// message outside the key's modulus is refused.
func TestSign(t *testing.T) {
	t.Parallel()
	private, public, err := blind.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	channel, poll := uuid.NewV7(), uuid.NewV7()
	v, again := blindtest.NewVoter(t, public, channel, poll), blindtest.NewVoter(t, public, channel, poll)
	if bytes.Equal(v.Blinded, again.Blinded) {
		t.Error("blinded alike")
	}
	signed, err := blind.Sign(private, v.Blinded)
	if err != nil {
		t.Fatal(err)
	}
	v.Finish(signed)
	if err := blindtest.Checked(channel, v.Digest, v.Ballot(1)).Check(public); err != nil {
		t.Errorf("ballot: %v", err)
	}
	for name, message := range map[string][]byte{"above the modulus": bytes.Repeat([]byte{0xff}, blind.TokenSize), "short": {1}} {
		if _, err := blind.Sign(private, message); !errors.Is(err, blind.ErrInvalid) {
			t.Errorf("%s: %v, want refused", name, err)
		}
	}
}
