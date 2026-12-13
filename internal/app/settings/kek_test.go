// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package settings

import (
	"context"
	"strings"
	"testing"

	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/crypto/v2/envelope/kekstatic"
)

var (
	oldKey = strings.Repeat("3c", 32)
	newKey = strings.Repeat("4d", 32)
)

// A sealed value names its key by a hash of it; after a rotation the
// current key seals and the older one still opens what it sealed.
func TestARotatedKEKSealsWithTheNewKeyAndOpensWithTheOld(t *testing.T) {
	ctx := context.Background()
	before, err := SecretsKEK.load(oldKey, "")
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := envelope.NewBox(before, "p").Seal(ctx, []byte("secret"), "row")
	if err != nil {
		t.Fatal(err)
	}
	after, err := SecretsKEK.load(newKey, "\n"+oldKey+"\n")
	if err != nil {
		t.Fatal(err)
	}
	plain, err := envelope.NewBox(after, "p").Open(ctx, sealed, "row")
	if err != nil || string(plain) != "secret" {
		t.Fatalf("open under the older key: %q, %v", plain, err)
	}
	fresh, err := envelope.NewBox(after, "p").Seal(ctx, []byte("secret"), "row")
	if err != nil {
		t.Fatal(err)
	}
	oldID, err := envelope.KeyID(sealed)
	if err != nil {
		t.Fatal(err)
	}
	newID, err := envelope.KeyID(fresh)
	if err != nil || newID != after.KeyID() || newID == oldID || !strings.HasPrefix(newID, "secrets-kek-") || strings.Contains(newID, newKey[:12]) {
		t.Errorf("key IDs %q then %q, current %q: %v", oldID, newID, after.KeyID(), err)
	}
}

func TestAKEKRefusesMalformedAndRepeatedKeys(t *testing.T) {
	for name, older := range map[string]string{
		"short older key": "2f2f",
		"repeated":        oldKey + "\n" + oldKey,
		"the current key": newKey,
	} {
		_, err := formerAIKeysKEK.load(newKey, older)
		if err == nil || !strings.Contains(err.Error(), "AI_KEYS_KEKS_OLDER") {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err := formerAIKeysKEK.load("", "")
	if err == nil || !strings.Contains(err.Error(), "AI_KEYS_KEK must") {
		t.Errorf("no key: %v", err)
	}
}

// Every role opens what was sealed before keys were named by their hash,
// and what the release before seals during a rolling deploy, under the
// first key's former name, with the oldest key.
func TestAKEKOpensValuesSealedUnderTheFirstKeysFormerName(t *testing.T) {
	ctx := context.Background()
	first, err := kekstatic.NewKEK("ai-keys-kek-1", []byte(strings.Repeat("\x3c", 32)))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := envelope.NewBox(first, "p").Seal(ctx, []byte("secret"), "row")
	if err != nil {
		t.Fatal(err)
	}
	for _, rotated := range []bool{false, true} {
		current, older := oldKey, ""
		if rotated {
			current, older = newKey, oldKey
		}
		kek, err := formerAIKeysKEK.load(current, older)
		if err != nil {
			t.Fatal(err)
		}
		plain, err := envelope.NewBox(kek, "p").Open(ctx, sealed, "row")
		if err != nil || string(plain) != "secret" {
			t.Errorf("rotated %v: %q, %v", rotated, plain, err)
		}
	}
}
