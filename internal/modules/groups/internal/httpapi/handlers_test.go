// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/claims"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/groupstest"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/internal/httpapi"
)

// A group created through the operations comes back with its members, and
// the list shows it.
func TestTheOperationsCreateAndListAGroup(t *testing.T) {
	people := &groupstest.People{}
	me := uuid.NewV7()
	people.Enable(me)
	service := groups.NewService(groups.Ports{Store: groupstest.NewStore(), People: people, Workspace: everyone{}})
	h := httpapi.NewHandlers(service, claims.New(service))
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: me, Role: identity.RoleMember, SessionID: uuid.NewV7()})
	members := []types.UUID{types.UUID(me)}
	created, err := h.CreateGroup(ctx, api.CreateGroupRequestObject{Body: &api.GroupRequest{Handle: "qa", DisplayName: "QA", MemberIds: &members}})
	apitest.Answer(t, created)
	if err != nil {
		t.Fatal(err)
	}
	g, ok := created.(api.CreateGroup201JSONResponse)
	if !ok || g.Handle != "qa" || len(g.MemberIds) != 1 || g.CreatedBy != types.UUID(me) {
		t.Fatalf("created %+v", created)
	}
	listed, err := h.ListGroups(ctx, api.ListGroupsRequestObject{})
	apitest.Answer(t, listed)
	if l, ok := listed.(api.ListGroups200JSONResponse); err != nil || !ok || len(l.Items) != 1 || l.Items[0].Id != g.Id {
		t.Errorf("listed %+v, %v", listed, err)
	}
}
