// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"bytes"
	"encoding/json/v2"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// The API says whether a token is set and never what it is, sealed or
// not.
func TestTheAPIAnswersOnlyThatABearerTokenIsSet(t *testing.T) {
	sealed := []byte("sealed-token-bytes")
	i := integrations.Integration{ID: uuid.NewV7(), Kind: integrations.KindAccount, URL: "https://tool.example.org/", Bearer: sealed}
	for name, v := range map[string]any{
		"account webhook": toAccountWebhook(i),
		"issued":          toIssuedAccountWebhook(integrations.Issued{Integration: i, Secret: "omsec_x"}),
		"webhook":         toWebhook(i),
		"command":         toCommand(i),
	} {
		body, err := json.Marshal(v)
		if err != nil || !bytes.Contains(body, []byte(`"bearerTokenSet":true`)) || bytes.Contains(body, sealed) ||
			bytes.Contains(body, []byte(`"bearerToken"`)) {
			t.Errorf("%s: %s, %v", name, body, err)
		}
	}
	i.Bearer = nil
	body, err := json.Marshal(toAccountWebhook(i))
	if err != nil || !bytes.Contains(body, []byte(`"bearerTokenSet":false`)) {
		t.Errorf("without a token: %s, %v", body, err)
	}
}
