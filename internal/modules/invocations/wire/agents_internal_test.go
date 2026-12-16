// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// accounts are identity's service accounts by id.
type accounts map[uuid.UUID]identity.User

func (a accounts) ServiceAccount(_ context.Context, id uuid.UUID) (identity.User, error) {
	u, ok := a[id]
	if !ok {
		return identity.User{}, identity.ErrNotFound
	}
	return u, nil
}

// An agent is what identity says of its account: a provisioning
// connection's account and a workflow's (which identity does not give as
// a service account) are none whatever webhook they have, a person's
// names its owner, the organization's nobody.
func TestAnAgentIsWhatIdentitySaysOfItsAccount(t *testing.T) {
	owner := uuid.NewV7()
	person, org, provisioning := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	a := agents{accounts{
		person:       {ID: person, Kind: identity.KindService, OwnerID: &owner},
		org:          {ID: org, Kind: identity.KindService},
		provisioning: {ID: provisioning, Kind: identity.KindService, Provisions: &identity.ProviderRef{}},
	}}
	for _, c := range []struct {
		name  string
		id    uuid.UUID
		owner uuid.UUID
		want  invocations.Runtime
	}{
		{"a person's", person, owner, invocations.RuntimeExternal},
		{"the organization's", org, invocations.Nobody, invocations.RuntimeExternal},
		{"a provisioning connection's", provisioning, invocations.Nobody, invocations.RuntimeNone},
		{"a workflow's", uuid.NewV7(), uuid.UUID{}, invocations.RuntimeNone},
	} {
		got, err := a.Agent(t.Context(), c.id)
		if err != nil {
			t.Fatal(err)
		}
		acc := got.Account
		acc.Webhook, acc.OptedIn = true, true
		if runtime := invocations.RuntimeOf(acc); runtime != c.want || got.Owner != c.owner {
			t.Errorf("%s: %s owned by %s", c.name, runtime, got.Owner)
		}
	}
}
