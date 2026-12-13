// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"encoding/json/v2"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/connectorstest"
)

// A revoke job carries everything the seal is bound to, so the work role
// opens the token it queued.
func TestARevokeJobOpensTheTokenItCarries(t *testing.T) {
	sealer := connectorstest.Sealer{}
	box := connectors.RemoteTokenBinding
	c := connectors.Connection{
		ID: uuid.NewV7(), ServerID: uuid.NewV7(), Side: connectors.SidePerson, OwnerID: uuid.NewV7(),
		Issuer: "https://auth.example", TokenEndpoint: "https://auth.example/token", ClientID: "client",
		RevocationEndpoint: "https://auth.example/revoke", Resource: "https://server.example/mcp", Subject: "sub",
	}
	sealed, err := sealer.Seal(t.Context(), []byte("tokens"), box(c)...)
	if err != nil {
		t.Fatal(err)
	}
	c.Sealed = sealed
	raw, err := json.Marshal(revokeArgsOf(c))
	if err != nil {
		t.Fatal(err)
	}
	var args revokeArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		t.Fatal(err)
	}
	if _, err := sealer.Open(t.Context(), args.Sealed, box(args.connection())...); err != nil {
		t.Errorf("the job's token does not open: %v", err)
	}
	if args.connection().Subject != c.Subject {
		t.Error("the job lost the subject the work role checks the grant by")
	}
}
