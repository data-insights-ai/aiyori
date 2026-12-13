// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/groupstest"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/internal/httpapi"
)

type everyone struct{}

func (everyone) Workspace(context.Context) (identity.Workspace, error) {
	return identity.Workspace{GroupCreation: identity.WhoEveryone}, nil
}

// A person's export lists the groups they are in, as the contract
// describes them, and their erasure takes them out, after chat.
func TestThePersonalPartExportsAndErasesTheMemberships(t *testing.T) {
	people := &groupstest.People{}
	person := uuid.NewV7()
	people.Enable(person)
	service := groups.NewService(groups.Ports{Store: groupstest.NewStore(), People: people, Workspace: everyone{}})
	as := identity.WithPrincipal(context.Background(), identity.Principal{UserID: person, Role: identity.RoleMember, SessionID: uuid.NewV7()})
	g, err := service.Create(as, groups.New{Handle: "qa", DisplayName: "QA", Members: []uuid.UUID{person}})
	if err != nil {
		t.Fatal(err)
	}
	part := httpapi.Personal(service)
	if part.Stage != module.StageData {
		t.Error("a membership only records the person: it erases after the core")
	}
	got := moduletest.Export(t, "groups", part, person)
	want := api.ExportedGroup{Id: types.UUID(g.ID), Handle: "qa", DisplayName: "QA"}
	if len(got.Groups) != 1 || got.Groups[0] != want {
		t.Errorf("exported %+v", got.Groups)
	}
	if err := part.Erase(t.Context(), module.Erasure{Person: person}); err != nil {
		t.Fatal(err)
	}
	if got := moduletest.Export(t, "groups", part, person); len(got.Groups) != 0 {
		t.Errorf("after the erasure %+v", got.Groups)
	}
}

// The export lists a group of a person whose account is disabled: the
// right of access covers all data held, and a disabled member stays in it.
func TestTheExportListsTheGroupsOfADisabledMember(t *testing.T) {
	people := &groupstest.People{}
	owner, person := uuid.NewV7(), uuid.NewV7()
	people.Enable(owner, person)
	service := groups.NewService(groups.Ports{Store: groupstest.NewStore(), People: people, Workspace: everyone{}})
	as := identity.WithPrincipal(context.Background(), identity.Principal{UserID: owner, Role: identity.RoleMember, SessionID: uuid.NewV7()})
	g, err := service.Create(as, groups.New{Handle: "qa", DisplayName: "QA", Members: []uuid.UUID{owner, person}})
	if err != nil {
		t.Fatal(err)
	}
	people.Disable(person)
	got := moduletest.Export(t, "groups", httpapi.Personal(service), person)
	if len(got.Groups) != 1 || got.Groups[0].Id != types.UUID(g.ID) {
		t.Errorf("exported %+v", got.Groups)
	}
}
