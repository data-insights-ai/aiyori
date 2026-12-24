// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// A data set names the workflow that stopped filling it to those alone who
// may read the workflow, an API key within its scopes.
func TestAWorkflowIsNamedToThoseWhoReadIt(t *testing.T) {
	e := workflowstest.NewEngine(time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC))
	ada, ben, channel := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for person, role := range map[uuid.UUID]chat.Role{ada: chat.RoleOwner, ben: chat.RoleMember} {
		e.People.Add(person, identity.KindPerson, false)
		e.Chat.Join(channel, person, role)
	}
	as := func(p identity.Principal) identity.Principal {
		p.Role = identity.RoleMember
		return p
	}
	create := func(r workflows.Request) uuid.UUID {
		t.Helper()
		r.Definition = []byte(`{"trigger":{"kind":"schedule","everyMinutes":60},"steps":[{"id":"w","kind":"wait","minutes":5}]}`)
		w, err := e.Workflows.Create(identity.WithPrincipal(t.Context(), as(identity.Principal{UserID: ada})), r)
		if err != nil {
			t.Fatal(err)
		}
		return w.ID
	}
	shared := create(workflows.Request{Scope: workflows.ScopeChannel, ChannelID: channel, Name: "Report"})
	own := create(workflows.Request{Scope: workflows.ScopePerson, Name: "My report"})
	f := fillers{store: e.Store, definitions: e.Workflows}
	for name, c := range map[string]struct {
		who      identity.Principal
		workflow uuid.UUID
		want     string
	}{
		"a channel's, to its reader":   {identity.Principal{UserID: ben}, shared, "Report"},
		"a person's, to them":          {identity.Principal{UserID: ada}, own, "My report"},
		"a person's, to another":       {identity.Principal{UserID: ben}, own, ""},
		"one that is gone":             {identity.Principal{UserID: ada}, uuid.NewV7(), ""},
		"a key without workflow:read":  {identity.Principal{UserID: ada, KeyID: uuid.NewV7(), Scopes: []string{"datasets:read"}}, shared, ""},
		"a key that may read workflow": {identity.Principal{UserID: ada, KeyID: uuid.NewV7(), Scopes: []string{readScope}}, shared, "Report"},
	} {
		got, err := f.NameOf(identity.WithPrincipal(t.Context(), as(c.who)), c.workflow)
		if err != nil || got != c.want {
			t.Errorf("%s: %q, %v, want %q", name, got, err, c.want)
		}
	}
}
