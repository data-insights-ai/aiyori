// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"net/http"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// derived says external for the accounts in it, as the invocations
// module derives it for one with a webhook and its owner's opt-in.
type derived map[uuid.UUID]identity.Runtime

func (d derived) ServiceRuntimes(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Runtime, error) {
	out := map[uuid.UUID]identity.Runtime{}
	for _, id := range ids {
		if r, ok := d[id]; ok {
			out[id] = r
		}
	}
	return out, nil
}

// A user shows where an agent's work runs: a service account none until
// the invocations module derives it external, a person none at all.
func TestAUserShowsItsRuntime(t *testing.T) {
	c, service := newClient(t)
	signUp(t, c, service)
	me := decode[api.User](t, c.do(http.MethodGet, "/me", nil))
	if me.Runtime != nil {
		t.Errorf("a person shows the runtime %v", *me.Runtime)
	}
	rec := c.do(http.MethodPost, "/service-accounts", map[string]any{"displayName": "Helper", "personal": true})
	agent := decode[api.User](t, rec)
	if agent.Runtime == nil || *agent.Runtime != api.UserRuntimeNone {
		t.Errorf("a new service account shows %v, want none", agent.Runtime)
	}
	service.SetRuntimes(derived{uuid.UUID(agent.Id): identity.RuntimeExternal})
	mine := decode[api.UserList](t, c.do(http.MethodGet, "/me/service-accounts", nil))
	if len(mine.Items) != 1 || mine.Items[0].Runtime == nil || *mine.Items[0].Runtime != api.UserRuntimeExternal {
		t.Errorf("my service accounts %+v, want it external", mine.Items)
	}
	all := decode[api.UserList](t, c.do(http.MethodGet, "/users?kind=service", nil))
	if len(all.Items) != 1 || all.Items[0].Runtime == nil || *all.Items[0].Runtime != api.UserRuntimeExternal {
		t.Errorf("the users %+v, want it external", all.Items)
	}
	entries := decode[api.DirectoryEntryList](t, c.do(http.MethodGet, "/directory/entries?id="+agent.Id.String()+"&id="+me.Id.String(), nil))
	if len(entries.Items) != 2 {
		t.Fatalf("the directory's entries %+v", entries.Items)
	}
	for _, e := range entries.Items {
		external := e.Runtime != nil && *e.Runtime == api.DirectoryEntryRuntimeExternal
		if (e.Id == agent.Id) != external || (e.Id == me.Id && e.Runtime != nil) {
			t.Errorf("the directory shows %s with %v", e.DisplayName, e.Runtime)
		}
	}
}
