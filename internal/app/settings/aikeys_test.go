// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package settings

import (
	"context"
	"testing"

	"github.com/bds421/rho-kit/crypto/v2/envelope"

	"github.com/data-insights-ai/aiyori/internal/app/keyring/keyringtest"
)

// The api seals with the public key and opens nothing; the work role opens
// what it sealed, and what the former symmetric AI_KEYS_KEK sealed.
func TestTheAPISealsAIKeysOnlyTheWorkRoleOpens(t *testing.T) {
	ctx := context.Background()
	private, public := keyringtest.X25519PEM(t)
	api, err := aiKeysSealer(public)
	if err != nil {
		t.Fatal(err)
	}
	formerKEK, err := formerAIKeysKEK.load(oldKey, "")
	if err != nil {
		t.Fatal(err)
	}
	work, err := aiKeysOpener(private, "", oldKey, "none")
	if err != nil {
		t.Fatal(err)
	}
	for _, sealer := range []envelope.KEK{api, formerKEK} {
		sealed, err := envelope.NewBox(sealer, "p").Seal(ctx, []byte("sk-1"), "row")
		if err != nil {
			t.Fatal(err)
		}
		if plain, err := envelope.NewBox(work, "p").Open(ctx, sealed, "row"); err != nil || string(plain) != "sk-1" {
			t.Errorf("the work role opened %q: %v", plain, err)
		}
		if _, err := envelope.NewBox(api, "p").Open(ctx, sealed, "row"); err == nil {
			t.Error("the api opened an AI key")
		}
	}
	if api.KeyID() != work.KeyID() {
		t.Errorf("the api seals under %s, the work role under %s", api.KeyID(), work.KeyID())
	}

	_, other := keyringtest.X25519PEM(t)
	t.Setenv(aiKeysPublic, other)
	var errs []error
	if CheckAIKeysPair(work, &errs); len(errs) != 1 {
		t.Errorf("a public key of another pair passed: %v", errs)
	}
}
