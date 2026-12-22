// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/http"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/encryptiontest"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/httpapi"
)

func TestErrorsMapToTheirStatus(t *testing.T) {
	for err, want := range map[error]int{
		encryption.ErrNotFound: http.StatusNotFound, encryption.ErrForbidden: http.StatusForbidden,
		encryption.ErrInvalidInput: http.StatusUnprocessableEntity, encryption.ErrConflict: http.StatusConflict,
		encryption.ErrRateLimited: http.StatusTooManyRequests,
	} {
		if got, ok := httpapi.Status(err); !ok || got != want {
			t.Errorf("%v: %d", err, got)
		}
	}
	if _, ok := httpapi.Status(errors.New("other")); ok {
		t.Error("another error mapped")
	}
}

// The keys come back as they went in; the export names devices but no key,
// and the erasure leaves nothing.
func TestKeysRoundTripAndThePersonalData(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	handlers := httpapi.NewHandlers(h.Account, h.Devices, h.Groups)
	ctx, id := h.Person()
	// Before the set-up the answer says so, with no error to log.
	got, err := handlers.GetEncryptionKeys(ctx, api.GetEncryptionKeysRequestObject{})
	apitest.Answer(t, got)
	if err != nil || got.(api.GetEncryptionKeys200JSONResponse).Keys != nil {
		t.Errorf("before: %+v, %v", got, err)
	}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	body := api.EncryptionSetUp{IdentityKey: pub, Recovery: []byte("r"), Passkey: api.PasskeyWrap{CredentialId: []byte("c"), Wrapped: []byte("w")}}
	setUpEncryptionKeys, err := handlers.SetUpEncryptionKeys(ctx, api.SetUpEncryptionKeysRequestObject{Body: &body})
	apitest.Answer(t, setUpEncryptionKeys)
	if err != nil {
		t.Fatal(err)
	}
	again := body
	again.Reset = new(false)
	setUpEncryptionKeys, err = handlers.SetUpEncryptionKeys(ctx, api.SetUpEncryptionKeysRequestObject{Body: &again})
	apitest.Answer(t, setUpEncryptionKeys)
	if !errors.Is(err, encryption.ErrConflict) {
		t.Errorf("a first set-up over keys: %v, want a conflict", err)
	}
	got, err = handlers.GetEncryptionKeys(ctx, api.GetEncryptionKeysRequestObject{})
	apitest.Answer(t, got)
	keys, ok := got.(api.GetEncryptionKeys200JSONResponse)
	if err != nil || !ok || keys.Keys == nil || string(keys.Keys.Recovery) != "r" || len(keys.Keys.Passkeys) != 1 {
		t.Errorf("keys: %+v, %v", got, err)
	}
	personal := httpapi.Personal(h.Account, h.Devices)
	if exported := moduletest.Export(t, encryption.ModuleName, personal, id); len(exported.Encryption) != 1 || !exported.Encryption[0].SetUp {
		t.Errorf("export: %+v", exported.Encryption)
	}
	if err := personal.Erase(t.Context(), module.Erasure{Person: id}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Account.Keys(ctx); !errors.Is(err, encryption.ErrNotFound) {
		t.Errorf("after the erasure: %v", err)
	}
}

// A member asking for a group not made yet gets an answer without one; to
// someone outside the channel it stays not found.
func TestAGroupNotMadeYetIsNoError(t *testing.T) {
	h := encryptiontest.NewHarness(t)
	handlers := httpapi.NewHandlers(h.Account, h.Devices, h.Groups)
	ada, outsider := h.SetUp(), h.SetUp()
	c := h.Encrypted(ada)
	got, err := handlers.GetEncryptionGroup(ada.Ctx, api.GetEncryptionGroupRequestObject{ChannelId: api.ChannelId(c.ID)})
	apitest.Answer(t, got)
	if err != nil || got.(api.GetEncryptionGroup200JSONResponse).Group != nil {
		t.Errorf("member: %+v, %v", got, err)
	}
	channelId, err := handlers.GetEncryptionGroup(outsider.Ctx, api.GetEncryptionGroupRequestObject{ChannelId: api.ChannelId(c.ID)})
	apitest.Answer(t, channelId)
	if err == nil {
		t.Error("an outsider got an answer")
	}
}
