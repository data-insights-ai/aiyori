// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/upkeep"
)

// upkeeps are a channel's workflows, none until one is created; full
// refuses the next.
type upkeeps struct {
	list []workflows.Workflow
	full bool
}

func (u *upkeeps) List(context.Context, uuid.UUID) ([]workflows.Workflow, error) { return u.list, nil }

func (u *upkeeps) Create(_ context.Context, r workflows.Request) (workflows.Workflow, error) {
	if u.full {
		return workflows.Workflow{}, &workflows.Invalid{Problems: []workflows.Problem{{Path: "/definition/steps/0/agentId"}}}
	}
	at := time.Now()
	w := workflows.Workflow{
		ID: uuid.NewV7(), Scope: r.Scope, ChannelID: r.ChannelID, OwnerID: uuid.NewV7(), Name: r.Name, Definition: r.Definition,
		BuiltIn: r.BuiltIn, Enabled: true, Version: 1, CreatedAt: at, UpdatedAt: at,
	}
	u.list = append(u.list, w)
	return w, nil
}

func (*upkeeps) Update(context.Context, uuid.UUID, workflows.Change) (workflows.Workflow, error) {
	return workflows.Workflow{}, errors.New("not asked")
}

type digest struct{}

func (digest) ChannelDigest(context.Context, uuid.UUID, uuid.UUID) (module.ChannelDigest, bool, error) {
	return module.ChannelDigest{Text: "We ship on Friday.", WrittenAt: time.Now()}, true, nil
}

// The upkeep and its digest answer as the contract says, and a refused
// setting names its field.
func TestTheUpkeepAnswersAsTheContractSays(t *testing.T) {
	store := &upkeeps{}
	h := NewHandlers(nil, nil, upkeep.New(store, digest{}))
	channel, agent := types.UUID(uuid.NewV7()), types.UUID(uuid.NewV7())
	reader := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7()})
	none, err := h.GetChannelDigest(reader, api.GetChannelDigestRequestObject{ChannelId: channel})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, none)
	if got := none.(api.GetChannelDigest200JSONResponse); got.AgentId != nil || got.Text != nil || got.WrittenAt != nil {
		t.Errorf("without one: %+v", got)
	}
	request := api.SetChannelUpkeepRequestObject{ChannelId: channel, Body: &api.ChannelUpkeep{AgentId: agent, MinMessages: new(3)}}
	set, err := h.SetChannelUpkeep(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, set)
	if got := set.(api.SetChannelUpkeep200JSONResponse); got.BuiltIn == nil || *got.BuiltIn != api.WorkflowBuiltInUpkeep {
		t.Errorf("set: %+v", got)
	}
	read, err := h.GetChannelDigest(reader, api.GetChannelDigestRequestObject{ChannelId: channel})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, read)
	if got := read.(api.GetChannelDigest200JSONResponse); got.AgentId == nil || *got.AgentId != agent || got.Text == nil || got.WrittenAt == nil {
		t.Errorf("digest: %+v", got)
	}
	keyed := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), KeyID: uuid.NewV7(), Scopes: []string{"workflow:read"}})
	digest := api.GetChannelDigestRequestObject{ChannelId: channel}
	_, err = h.GetChannelDigest(keyed, digest)
	if status, ok := Status(err); !ok || status != http.StatusForbidden {
		t.Errorf("a key without chat:read: %d %v", status, err)
	}
	store.list, store.full = nil, true
	_, err = h.SetChannelUpkeep(t.Context(), request)
	if status, ok := Status(err); !ok || status != http.StatusUnprocessableEntity || !Detail(err) {
		t.Errorf("refused: %d %v", status, err)
	}
}
